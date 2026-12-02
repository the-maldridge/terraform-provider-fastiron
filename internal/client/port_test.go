package client

import (
	"reflect"
	"strings"
	"testing"
)

func TestParsePortRef(t *testing.T) {
	tests := map[string]struct {
		in, want, errMsg string
	}{
		"plain":        {in: "1/1/12", want: "1/1/12"},
		"leading zero": {in: "01/01/012", want: "1/1/12"},
		"spaces":       {in: " 1/3/2 ", want: "1/3/2"},
		"two parts":    {in: "1/12", errMsg: "want unit/slot/port"},
		"bare number":  {in: "12", errMsg: "want unit/slot/port"},
		"empty part":   {in: "1//2", errMsg: "want unit/slot/port"},
		"signed":       {in: "1/+1/2", errMsg: "want unit/slot/port"},
		"zero":         {in: "1/0/2", errMsg: "slot 0 out of range"},
		"big unit":     {in: "13/1/1", errMsg: "unit 13 out of range"},
		"big port":     {in: "1/1/129", errMsg: "port 129 out of range"},
		"mgmt":         {in: "mgmt1", errMsg: "want unit/slot/port"},
		"empty":        {in: "", errMsg: "want unit/slot/port"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParsePortRef(tc.in)
			if tc.errMsg != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errMsg) {
					t.Fatalf("ParsePortRef(%q) = %q, %v; want error containing %q", tc.in, got, err, tc.errMsg)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParsePortRef(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestSortPortsIsNumeric(t *testing.T) {
	got := []string{"1/3/1", "1/1/10", "2/1/1", "1/1/2", "junk", "1/2/1"}
	SortPorts(got)
	want := []string{"1/1/2", "1/1/10", "1/2/1", "1/3/1", "2/1/1", "junk"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SortPorts = %v, want %v", got, want)
	}
}

func TestParsePortList(t *testing.T) {
	tests := map[string]struct {
		in   string
		want []string
	}{
		"single":        {"ethe 1/1/12", []string{"1/1/12"}},
		"range":         {"ethe 1/3/1 to 1/3/2 ", []string{"1/3/1", "1/3/2"}},
		"icx00 vlan 10": {"ethe 1/1/1 to 1/1/3 ethe 1/1/12 ethe 1/3/1 to 1/3/2 ", []string{"1/1/1", "1/1/2", "1/1/3", "1/1/12", "1/3/1", "1/3/2"}},
		"unsorted":      {"ethe 1/2/1 ethe 1/1/9", []string{"1/1/9", "1/2/1"}},
		"overlap":       {"ethe 1/1/1 to 1/1/3 ethe 1/1/2 to 1/1/4", []string{"1/1/1", "1/1/2", "1/1/3", "1/1/4"}},
		"ethernet":      {"ethernet 1/1/1 ETHE 1/1/2", []string{"1/1/1", "1/1/2"}},
		"one port span": {"ethe 1/1/5 to 1/1/5", []string{"1/1/5"}},
		"crlf":          {"ethe 1/1/1\r\n", []string{"1/1/1"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParsePortList(tc.in)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParsePortList(%q) = %v, %v; want %v", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestParsePortListErrors(t *testing.T) {
	tests := map[string]struct {
		in, errMsg string
	}{
		"empty":         {"", "empty port list"},
		"blank":         {"  \n", "empty port list"},
		"no keyword":    {"1/1/1", "unexpected"},
		"trailing ethe": {"ethe 1/1/1 ethe", "without a port"},
		"trailing to":   {"ethe 1/1/1 to", "without a port"},
		"cross slot":    {"ethe 1/1/1 to 1/2/2", "crosses modules"},
		"cross unit":    {"ethe 1/1/1 to 2/1/2", "crosses modules"},
		"backwards":     {"ethe 1/1/5 to 1/1/2", "backwards"},
		"bad port":      {"ethe 1/1", "want unit/slot/port"},
		"stray word":    {"ethe 1/1/1 and 1/1/2", "unexpected"},
		"half range":    {"ethe 1/1/1 to 1/1", "want unit/slot/port"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParsePortList(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.errMsg) {
				t.Fatalf("ParsePortList(%q) = %v, %v; want error containing %q", tc.in, got, err, tc.errMsg)
			}
		})
	}
}

func TestFormatPortList(t *testing.T) {
	tests := map[string]struct {
		in   []string
		want string
	}{
		"empty":         {nil, ""},
		"single":        {[]string{"1/1/12"}, "ethe 1/1/12"},
		"pair":          {[]string{"1/3/2", "1/3/1"}, "ethe 1/3/1 to 1/3/2"},
		"icx00 vlan 10": {[]string{"1/3/1", "1/1/12", "1/1/2", "1/1/1", "1/3/2", "1/1/3"}, "ethe 1/1/1 to 1/1/3 ethe 1/1/12 ethe 1/3/1 to 1/3/2"},
		"gap":           {[]string{"1/1/1", "1/1/3"}, "ethe 1/1/1 ethe 1/1/3"},
		"slot edge":     {[]string{"1/1/12", "1/2/1"}, "ethe 1/1/12 ethe 1/2/1"},
		"unit edge":     {[]string{"1/1/1", "2/1/2"}, "ethe 1/1/1 ethe 2/1/2"},
		"numeric order": {[]string{"1/1/9", "1/1/10", "1/1/11"}, "ethe 1/1/9 to 1/1/11"},
		"duplicates":    {[]string{"1/1/1", "01/1/1", "1/1/2"}, "ethe 1/1/1 to 1/1/2"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := FormatPortList(tc.in)
			if err != nil || got != tc.want {
				t.Fatalf("FormatPortList(%v) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
		})
	}
	if _, err := FormatPortList([]string{"1/1/1", "mgmt1"}); err == nil {
		t.Error("FormatPortList accepted mgmt1")
	}
}

// TestPortListRoundTrip checks that formatting and parsing agree on
// every list in the icx00 config, and that FormatPortList reproduces
// the switch's own spelling.
func TestPortListRoundTrip(t *testing.T) {
	for _, line := range []string{
		"ethe 1/1/1 to 1/1/3 ethe 1/1/12 ethe 1/3/1 to 1/3/2",
		"ethe 1/3/1 to 1/3/2",
		"ethe 1/1/4 to 1/1/11",
		"ethe 1/1/12 ethe 1/2/1 to 1/2/2",
	} {
		ports, err := ParsePortList(line)
		if err != nil {
			t.Fatalf("ParsePortList(%q): %v", line, err)
		}
		got, err := FormatPortList(ports)
		if err != nil || got != line {
			t.Errorf("FormatPortList(ParsePortList(%q)) = %q, %v", line, got, err)
		}
	}
}

// TestFixtureVLANPortLists parses every "ethe" line of the recorded
// running config.
func TestFixtureVLANPortLists(t *testing.T) {
	n := 0
	for _, line := range configLines(fixtureConfig(t)) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "tagged ")
		if !ok {
			if rest, ok = strings.CutPrefix(strings.TrimSpace(line), "untagged "); !ok {
				continue
			}
		}
		if _, err := ParsePortList(rest); err != nil {
			t.Errorf("%q: %v", line, err)
		}
		n++
	}
	if n != 6 {
		t.Errorf("parsed %d tagged/untagged lines, want 6", n)
	}
}
