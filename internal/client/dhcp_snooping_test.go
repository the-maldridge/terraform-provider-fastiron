package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigDHCPSnooping(t *testing.T) {
	got, err := ParseRunningConfigDHCPSnooping(fixtureConfig(t))
	if err != nil || !reflect.DeepEqual(got, []int{10, 15, 25}) {
		t.Fatalf("icx00 = %v, %v; want [10 15 25]", got, err)
	}
	tests := map[string][]int{
		"end\n": {},
		"ip dhcp snooping vlan 30 to 32 5 \r\nip dhcp snooping vlan 7\r\nip dhcp snooping relay information\r\nend\r\n": {5, 7, 30, 31, 32},
		"interface ethernet 1/3/1\n ip dhcp snooping vlan 99\nend\n":                                                    {},
	}
	for cfg, want := range tests {
		got, err := ParseRunningConfigDHCPSnooping(cfg)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q = %v, %v; want %v", cfg, got, err, want)
		}
	}
	for _, bad := range []string{"ip dhcp snooping vlan 10 to\nend\n", "ip dhcp snooping vlan 5000\nend\n", "ip dhcp snooping vlan 20 to 10\nend\n"} {
		if _, err := ParseRunningConfigDHCPSnooping(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestBuildDHCPSnoopingConfig(t *testing.T) {
	tests := []struct {
		cur, want []int
		out       string
	}{
		{[]int{10, 15, 25}, []int{25, 15, 10}, ""},
		{nil, []int{15, 10}, "ip dhcp snooping vlan 10\nip dhcp snooping vlan 15"},
		{[]int{10, 15, 25}, []int{15, 30}, "no ip dhcp snooping vlan 10\nno ip dhcp snooping vlan 25\nip dhcp snooping vlan 30"},
		{[]int{10}, nil, "no ip dhcp snooping vlan 10"},
	}
	for _, tc := range tests {
		if got := BuildDHCPSnoopingConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%v -> %v = %q, want %q", tc.cur, tc.want, got, tc.out)
		}
	}
}
