package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigIGMP(t *testing.T) {
	// The forms recorded on icx00 in VLAN 25.
	got, err := ParseRunningConfigIGMP("vlan 25 name Media by port\r\n tagged ethe 1/3/1 to 1/3/2 \r\n multicast passive\r\n multicast version 3\r\n!\r\n" +
		"vlan 26 by port\r\n multicast active\r\n multicast router-port ethe 1/3/1\r\n!\r\nend\r\n")
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]IGMPConfig{25: {VLAN: 25, Mode: "passive", Version: 3}, 26: {VLAN: 26, Mode: "active"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	icx00, err := ParseRunningConfigIGMP(fixtureConfig(t))
	if err != nil || len(icx00) != 5 || icx00[25] != (IGMPConfig{VLAN: 25}) {
		t.Fatalf("icx00 = %+v, %v", icx00, err)
	}
}

func TestBuildIGMPConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		cur, want IGMPConfig
		out       string
	}{
		"same":   {IGMPConfig{VLAN: 25}, IGMPConfig{VLAN: 25}, ""},
		"on":     {IGMPConfig{VLAN: 25}, IGMPConfig{VLAN: 25, Mode: "passive", Version: 3}, "vlan 25\nmulticast version 3\nmulticast passive\nexit"},
		"switch": {IGMPConfig{VLAN: 25, Mode: "passive"}, IGMPConfig{VLAN: 25, Mode: "active"}, "vlan 25\nno multicast passive\nmulticast active\nexit"},
		"off":    {IGMPConfig{VLAN: 25, Mode: "passive", Version: 3}, IGMPConfig{VLAN: 25}, "vlan 25\nno multicast version 3\nno multicast passive\nexit"},
	} {
		if got := BuildIGMPConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%s: got %q, want %q", name, got, tc.out)
		}
	}
}
