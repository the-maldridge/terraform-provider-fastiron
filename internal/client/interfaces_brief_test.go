package client

import (
	"os"
	"strings"
	"testing"
)

func TestParseShowInterfacesBrief(t *testing.T) {
	b, err := os.ReadFile("../../fixtures/fastiron_icx00/shows/show_interfaces.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseShowInterfacesBrief(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 16 || got[0].Port != "1/1/1" || got[15].Port != "1/3/2" {
		t.Fatalf("got %d ports: %+v", len(got), got)
	}
	want := PortStatus{Port: "1/3/1", Link: "Up", STPState: "Forward", Duplex: "Full", Speed: "10G", Tagged: true, PVID: 1, MAC: "d4c1.9e8c.10a3"}
	if got[14] != want {
		t.Fatalf("1/3/1 = %+v", got[14])
	}
	if want := (PortStatus{Port: "1/1/4", Link: "Down", STPState: "None", PVID: 10, MAC: "d4c1.9e8c.1097"}); got[3] != want {
		t.Fatalf("1/1/4 = %+v", got[3])
	}
}

// Recorded on icx00 with 1/1/11 disabled and named, and 1/1/9-10 in
// LAG 20: the LAG has a row of its own, which is not a data port.
func TestParseShowInterfacesBriefLAG(t *testing.T) {
	out := "Port       Link    State   Dupl Speed Trunk Tag Pvid Pri MAC             Name\r\n" +
		"1/1/9      Down    None    None None  20    No  10   0   d4c1.9e8c.109c                 \r\n" +
		"1/1/11     Disable None    None None  None  No  10   0   d4c1.9e8c.109e  tfprobe        \r\n" +
		"lg20       Down    None    None None  20    No  10   0   d4c1.9e8c.109c\r\n"
	got, err := ParseShowInterfacesBrief(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Port != "1/1/9" || got[1] != (PortStatus{Port: "1/1/11", Link: "Disable", STPState: "None", PVID: 10, MAC: "d4c1.9e8c.109e"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseShowInterfacesBriefHalfRead(t *testing.T) {
	const head = "Port       Link    State   Dupl Speed Trunk Tag Pvid Pri MAC             Name\n"
	for name, out := range map[string]string{
		"no header": "1/1/1      Down    None    None None  None  Yes 1    0   d4c1.9e8c.1094\n",
		"cut row":   head + "1/1/1      Down    None    None None  None  Ye\n",
		"cut mac":   head + "1/1/1      Down    None    None None  None  Yes 1    0   d4c1.9e8\n",
		"cut pvid":  head + "1/1/1      Down    None    None None  None  Yes 1x   0   d4c1.9e8c.1094\n",
	} {
		if _, err := ParseShowInterfacesBrief(out); err == nil {
			t.Errorf("%s: no error", name)
		} else if name != "no header" && !strings.Contains(err.Error(), "half-read") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
