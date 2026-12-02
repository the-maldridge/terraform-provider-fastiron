package client

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseRunningConfigVLANsFixture(t *testing.T) {
	got, err := ParseRunningConfigVLANs(fixtureConfig(t))
	if err != nil {
		t.Fatalf("ParseRunningConfigVLANs: %v", err)
	}
	want := map[int]VLANConfig{
		1:  {ID: 1, Name: "DEFAULT-VLAN", Tagged: []string{}, Untagged: []string{}},
		10: {ID: 10, Name: "LAN", Tagged: []string{"1/1/1", "1/1/2", "1/1/3", "1/1/12", "1/3/1", "1/3/2"}, Untagged: []string{"1/1/4", "1/1/5", "1/1/6", "1/1/7", "1/1/8", "1/1/9", "1/1/10", "1/1/11"}},
		15: {ID: 15, Name: "Trusted", Tagged: []string{"1/1/1", "1/1/2", "1/1/3", "1/1/12", "1/3/1", "1/3/2"}, Untagged: []string{}},
		25: {ID: 25, Name: "Media", Tagged: []string{"1/3/1", "1/3/2"}, Untagged: []string{}},
		30: {ID: 30, Name: "MGMT", Tagged: []string{"1/3/1", "1/3/2"}, Untagged: []string{"1/1/12", "1/2/1", "1/2/2"}, Management: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseRunningConfigVLANs =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParseRunningConfigVLANsForms(t *testing.T) {
	tests := map[string]struct {
		cfg  string
		want VLANConfig
	}{
		"no name":          {"vlan 20 by port\nend\n", VLANConfig{ID: 20, Tagged: []string{}, Untagged: []string{}}},
		"no by port":       {"vlan 20 name X\nend\n", VLANConfig{ID: 20, Name: "X", Tagged: []string{}, Untagged: []string{}}},
		"member lines add": {"vlan 20 name X by port\n tagged ethe 1/1/1\n tagged ethe 1/1/3\n!\nend\n", VLANConfig{ID: 20, Name: "X", Tagged: []string{"1/1/1", "1/1/3"}, Untagged: []string{}}},
		"crlf":             {"vlan 20 name X by port\r\n untagged ethe 1/1/9 to 1/1/10 \r\nend\r\n", VLANConfig{ID: 20, Name: "X", Tagged: []string{}, Untagged: []string{"1/1/9", "1/1/10"}}},
		"other lines":      {"vlan 20 name X by port\n router-interface ve 20\n spanning-tree\nend\n", VLANConfig{ID: 20, Name: "X", Tagged: []string{}, Untagged: []string{}}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParseRunningConfigVLANs(tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got[tc.want.ID], tc.want) {
				t.Fatalf("got %+v, want %+v", got[tc.want.ID], tc.want)
			}
		})
	}
}

func TestParseRunningConfigVLANsErrors(t *testing.T) {
	tests := map[string]string{
		"bare tagged":     "vlan 20 by port\n tagged\nend\n",
		"bare untagged":   "vlan 20 by port\n untagged \nend\n",
		"cross module":    "vlan 20 by port\n tagged ethe 1/1/1 to 1/2/1\nend\n",
		"cut off list":    "vlan 20 by port\n tagged ethe 1/1/1 ethe\nend\n",
		"by protocol":     "vlan 20 by protocol\nend\n",
		"id out of range": "vlan 5000 by port\nend\n",
		"bad header":      "vlan x by port\nend\n",
	}
	for name, cfg := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseRunningConfigVLANs(cfg); err == nil {
				t.Fatal("expected an error, got none")
			}
		})
	}
}

func vlan(id int, name string, tagged, untagged []string) VLANConfig {
	return VLANConfig{ID: id, Name: name, Tagged: nonNil(tagged), Untagged: nonNil(untagged)}
}

func TestBuildVLANConfig(t *testing.T) {
	cur10 := vlan(10, "LAN", []string{"1/1/1", "1/1/2"}, []string{"1/1/4", "1/1/5"})
	tests := map[string]struct {
		current *VLANConfig
		desired VLANConfig
		others  map[int]VLANConfig
		want    string
	}{
		"create": {
			desired: vlan(20, "IOT", []string{"1/3/1", "1/3/2"}, []string{"1/1/7"}),
			want:    "vlan 20 name IOT by port\ntagged ethe 1/3/1 to 1/3/2\nuntagged ethe 1/1/7\nexit",
		},
		"create nameless": {
			desired: vlan(20, "", nil, nil),
			want:    "vlan 20 by port\nexit",
		},
		"no change": {
			current: &cur10,
			desired: cur10,
			want:    "",
		},
		"rename": {
			current: &cur10,
			desired: vlan(10, "LAN2", cur10.Tagged, cur10.Untagged),
			want:    "vlan 10 name LAN2\nexit",
		},
		"empty desired name keeps the name": {
			current: &cur10,
			desired: vlan(10, "", cur10.Tagged, cur10.Untagged),
			want:    "",
		},
		"removals before additions": {
			current: &cur10,
			desired: vlan(10, "LAN", []string{"1/1/2", "1/1/3"}, []string{"1/1/5", "1/1/6"}),
			want:    "vlan 10\nno tagged ethe 1/1/1\nno untagged ethe 1/1/4\ntagged ethe 1/1/3\nuntagged ethe 1/1/6\nexit",
		},
		"tagged to untagged in one vlan": {
			current: &cur10,
			desired: vlan(10, "LAN", []string{"1/1/1"}, []string{"1/1/2", "1/1/4", "1/1/5"}),
			want:    "vlan 10\nno tagged ethe 1/1/2\nuntagged ethe 1/1/2\nexit",
		},
		"empty out": {
			current: &cur10,
			desired: vlan(10, "LAN", nil, nil),
			want:    "vlan 10\nno tagged ethe 1/1/1 to 1/1/2\nno untagged ethe 1/1/4 to 1/1/5\nexit",
		},
		"untagged move steals from another vlan first": {
			current: &cur10,
			desired: vlan(10, "LAN", cur10.Tagged, []string{"1/1/4", "1/1/5", "1/1/12", "1/2/1"}),
			others: map[int]VLANConfig{
				10: cur10,
				30: vlan(30, "MGMT", nil, []string{"1/1/12", "1/2/1", "1/2/2"}),
			},
			want: "vlan 30\nno untagged ethe 1/1/12 ethe 1/2/1\nexit\n" +
				"vlan 10\nuntagged ethe 1/1/12 ethe 1/2/1\nexit",
		},
		"steal merges ranges per vlan": {
			current: &cur10,
			desired: vlan(10, "LAN", cur10.Tagged, []string{"1/1/4", "1/1/5", "1/2/1", "1/2/2"}),
			others: map[int]VLANConfig{
				10: cur10,
				30: vlan(30, "MGMT", nil, []string{"1/2/1", "1/2/2"}),
			},
			want: "vlan 30\nno untagged ethe 1/2/1 to 1/2/2\nexit\n" +
				"vlan 10\nuntagged ethe 1/2/1 to 1/2/2\nexit",
		},
		"tagged add is not stolen": {
			current: &cur10,
			desired: vlan(10, "LAN", []string{"1/1/1", "1/1/2", "1/1/12"}, cur10.Untagged),
			others: map[int]VLANConfig{
				10: cur10,
				30: vlan(30, "MGMT", nil, []string{"1/1/12"}),
			},
			want: "vlan 10\ntagged ethe 1/1/12\nexit",
		},
		"default vlan is never stolen from": {
			current: &cur10,
			desired: vlan(10, "LAN", cur10.Tagged, []string{"1/1/4", "1/1/5", "1/1/9"}),
			others: map[int]VLANConfig{
				1:  vlan(1, "DEFAULT-VLAN", nil, []string{"1/1/9"}),
				10: cur10,
			},
			want: "vlan 10\nuntagged ethe 1/1/9\nexit",
		},
		"create takes ports from other vlans": {
			desired: vlan(40, "NEW", nil, []string{"1/1/4"}),
			others:  map[int]VLANConfig{10: cur10},
			want:    "vlan 10\nno untagged ethe 1/1/4\nexit\nvlan 40 name NEW by port\nuntagged ethe 1/1/4\nexit",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := BuildVLANConfig(tc.current, tc.desired, tc.others)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("BuildVLANConfig =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestBuildVLANConfigSplitsLongLists(t *testing.T) {
	// Every other port on a 48 port module: 24 runs, longer than a line.
	var ports []string
	for n := 1; n <= 48; n += 2 {
		ports = append(ports, Port{1, 1, n}.String())
	}
	got, err := BuildVLANConfig(nil, VLANConfig{ID: 20, Untagged: ports}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got, "\n")
	untagged := 0
	for _, l := range lines {
		if len(l) > maxLineLen {
			t.Errorf("line %q is %d characters, limit %d", l, len(l), maxLineLen)
		}
		if strings.HasPrefix(l, "untagged ") {
			untagged++
		}
	}
	if untagged < 2 {
		t.Errorf("long list sent as %d untagged lines, want it split:\n%s", untagged, got)
	}
	// What was sent must parse back to the same ports.
	cfg := "vlan 20 by port\n"
	for _, l := range lines {
		if strings.HasPrefix(l, "untagged ") {
			cfg += " " + l + "\n"
		}
	}
	vlans, err := ParseRunningConfigVLANs(cfg + "end\n")
	if err != nil || !reflect.DeepEqual(vlans[20].Untagged, ports) {
		t.Fatalf("round trip = %v, %v; want %v", vlans[20].Untagged, err, ports)
	}
}

func TestBuildVLANDelete(t *testing.T) {
	if got := BuildVLANDelete(10); got != "no vlan 10" {
		t.Errorf("BuildVLANDelete(10) = %q", got)
	}
}

func TestPortDiff(t *testing.T) {
	add, rm := PortDiff([]string{"1/1/1", "1/1/2"}, []string{"1/1/2", "1/1/10", "1/1/3"})
	if !reflect.DeepEqual(add, []string{"1/1/3", "1/1/10"}) || !reflect.DeepEqual(rm, []string{"1/1/1"}) {
		t.Fatalf("PortDiff = %v, %v", add, rm)
	}
}

func TestFormatPortListLines(t *testing.T) {
	got, err := FormatPortListLines([]string{"1/1/1", "1/1/2", "1/1/4", "1/1/6"}, 24)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ethe 1/1/1 to 1/1/2", "ethe 1/1/4 ethe 1/1/6"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FormatPortListLines = %q, want %q", got, want)
	}
}

func TestManagementVLAN(t *testing.T) {
	vlans, err := ParseRunningConfigVLANs(fixtureConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ManagementVLAN(vlans); err != nil || got != 30 {
		t.Fatalf("ManagementVLAN(icx00) = %d, %v; want 30", got, err)
	}

	none := map[int]VLANConfig{1: {ID: 1}, 10: {ID: 10}}
	if got, err := ManagementVLAN(none); err != nil || got != 0 {
		t.Fatalf("ManagementVLAN(none) = %d, %v; want 0", got, err)
	}

	two := map[int]VLANConfig{10: {ID: 10, Management: true}, 30: {ID: 30, Management: true}}
	if _, err := ManagementVLAN(two); err == nil || !strings.Contains(err.Error(), "10 and 30") {
		t.Fatalf("ManagementVLAN(two) err = %v, want one naming VLANs 10 and 30", err)
	}
}

func TestBuildManagementVLANConfig(t *testing.T) {
	if got, want := BuildManagementVLANConfig(30, true), "vlan 30\nmanagement-vlan\nexit"; got != want {
		t.Fatalf("set = %q, want %q", got, want)
	}
	if got, want := BuildManagementVLANConfig(30, false), "vlan 30\nno management-vlan\nexit"; got != want {
		t.Fatalf("unset = %q, want %q", got, want)
	}
}
