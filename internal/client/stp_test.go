package client

import (
	"reflect"
	"testing"
)

// The forms recorded on icx00's console in a throwaway VLAN 4000.
const stpConfig = "vlan 4000 name tfprobe by port\r\n tagged ethe 1/1/11 \r\n spanning-tree 802-1w\r\n spanning-tree 802-1w priority 8192\r\n spanning-tree 802-1w ethe 1/1/11 priority 64\r\n!\r\n" +
	"vlan 4001 by port\r\n spanning-tree priority 4096\r\n spanning-tree ethe 1/1/9 to 1/1/10 priority 32\r\n!\r\n" +
	"vlan 4002 by port\r\n no spanning-tree\r\n!\r\n" +
	"interface ethernet 1/1/11\r\n spanning-tree root-protect\r\n spanning-tree 802-1w admin-edge-port\r\n stp-bpdu-guard\r\n!\r\nend\r\n"

func TestParseRunningConfigSTP(t *testing.T) {
	got, err := ParseRunningConfigSTP(stpConfig)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]STPConfig{
		4000: {VLAN: 4000, Protocol: STP8021W, Priority: 8192, PortPriorities: map[string]int{"1/1/11": 64}},
		4001: {VLAN: 4001, Protocol: STP8021D, Priority: 4096, PortPriorities: map[string]int{"1/1/9": 32, "1/1/10": 32}},
		4002: {VLAN: 4002, Disabled: true, Protocol: STP8021D, Priority: DefaultSTPPriority, PortPriorities: map[string]int{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	icx00, err := ParseRunningConfigSTP(fixtureConfig(t))
	if err != nil || len(icx00) != 5 || !reflect.DeepEqual(icx00[10], DefaultSTP(10)) {
		t.Fatalf("icx00 = %+v, %v", icx00, err)
	}
	ifaces, err := ParseRunningConfigInterfaces(stpConfig)
	if err != nil || ifaces["1/1/11"] != (InterfaceConfig{Port: "1/1/11", STPRootProtect: true, STPBPDUGuard: true, STPAdminEdgePort: true}) {
		t.Fatalf("1/1/11 = %+v, %v", ifaces["1/1/11"], err)
	}
}

func TestBuildSTPConfig(t *testing.T) {
	def := DefaultSTP(20)
	tests := map[string]struct {
		cur, want STPConfig
		out       string
	}{
		"same": {def, def, ""},
		"off":  {def, STPConfig{VLAN: 20, Disabled: true}, "vlan 20\nno spanning-tree\nexit"},
		"off from rstp": {STPConfig{VLAN: 20, Protocol: STP8021W, Priority: DefaultSTPPriority}, STPConfig{VLAN: 20, Disabled: true},
			"vlan 20\nno spanning-tree 802-1w\nno spanning-tree\nexit"},
		"on": {STPConfig{VLAN: 20, Disabled: true, Protocol: STP8021D, Priority: 4096}, def, "vlan 20\nspanning-tree\nexit"},
		"rstp with priorities": {def, STPConfig{VLAN: 20, Protocol: STP8021W, Priority: 8192, PortPriorities: map[string]int{"1/1/11": 64}},
			"vlan 20\nspanning-tree 802-1w\nspanning-tree 802-1w priority 8192\nspanning-tree 802-1w ethe 1/1/11 priority 64\nexit"},
		"back to 802.1d resets": {STPConfig{VLAN: 20, Protocol: STP8021W, Priority: 8192, PortPriorities: map[string]int{"1/1/11": 64}},
			STPConfig{VLAN: 20, Protocol: STP8021D, Priority: 4096, PortPriorities: map[string]int{}},
			"vlan 20\nno spanning-tree 802-1w\nspanning-tree priority 4096\nexit"},
		"priority default": {STPConfig{VLAN: 20, Protocol: STP8021D, Priority: 4096, PortPriorities: map[string]int{"1/1/9": 32, "1/1/10": 32}},
			STPConfig{VLAN: 20, Protocol: STP8021D, Priority: DefaultSTPPriority, PortPriorities: map[string]int{"1/1/10": 16}},
			"vlan 20\nno spanning-tree priority 4096\nno spanning-tree ethe 1/1/9 priority 32\nspanning-tree ethe 1/1/10 priority 16\nexit"},
	}
	for name, tc := range tests {
		if got := BuildSTPConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%s: got %q, want %q", name, got, tc.out)
		}
	}
}

func TestBuildInterfaceConfigSTP(t *testing.T) {
	got := BuildInterfaceConfig(InterfaceConfig{Port: "1/1/11", STPBPDUGuard: true}, InterfaceConfig{Port: "1/1/11", STPRootProtect: true, STPAdminEdgePort: true})
	if want := "interface ethernet 1/1/11\nspanning-tree root-protect\nno stp-bpdu-guard\nspanning-tree 802-1w admin-edge-port\nexit"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
