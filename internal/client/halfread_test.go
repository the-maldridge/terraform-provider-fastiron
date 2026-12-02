package client

import (
	"strings"
	"testing"
)

// TestParsersRejectHalfReadLines feeds each running-config parser a line
// cut short and expects an error quoting it rather than the setting
// silently reading as absent.
func TestParsersRejectHalfReadLines(t *testing.T) {
	vlans := func(s string) error { _, err := ParseRunningConfigVLANs(s); return err }
	hostname := func(s string) error { _, err := ParseRunningConfigHostname(s); return err }
	ifaces := func(s string) error { _, err := ParseRunningConfigInterfaces(s); return err }
	snooping := func(s string) error { _, err := ParseRunningConfigDHCPSnooping(s); return err }
	aaa := func(s string) error { _, err := ParseRunningConfigAAA(s); return err }

	tests := map[string]struct {
		parse func(string) error
		cfg   string
		line  string
	}{
		"hostname":            {hostname, "hostname\nend\n", "hostname"},
		"vlan header":         {vlans, "vlan x by port\nend\n", "vlan x by port"},
		"vlan tagged":         {vlans, "vlan 10 by port\n tagged\nend\n", "tagged"},
		"vlan untagged":       {vlans, "vlan 10 by port\n untagged \nend\n", "untagged"},
		"interface header":    {ifaces, "interface ethernet 1/3\nend\n", "interface ethernet 1/3"},
		"interface port-name": {ifaces, "interface ethernet 1/3/1\n port-name\nend\n", "port-name"},
		"aaa login empty":     {aaa, "aaa authentication login default\nend\n", "aaa authentication login default"},
		"aaa login cut":       {aaa, "aaa authentication login default loc\nend\n", "loc"},
		"aaa web cut":         {aaa, "aaa authentication web-server default radius lo\nend\n", "radius lo"},
		"dhcp snooping vlan":  {snooping, "ip dhcp snooping vlan\nend\n", "ip dhcp snooping vlan"},
		"interface speed":     {ifaces, "interface ethernet 1/3/2\n speed-duplex\nend\n", "speed-duplex"},
		"interface dhcp":      {ifaces, "interface ethernet 1/3/1\n dhcp snooping tr\nend\n", "dhcp snooping tr"},
		"management-vlan":     {vlans, "vlan 30 by port\n management-vlan 30\nend\n", "management-vlan 30"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := tc.parse(tc.cfg)
			if err == nil || !strings.Contains(err.Error(), tc.line) {
				t.Fatalf("err = %v, want an error quoting %q", err, tc.line)
			}
		})
	}
}
