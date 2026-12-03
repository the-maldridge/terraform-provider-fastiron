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
