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

	tests := map[string]struct {
		parse func(string) error
		cfg   string
		line  string
	}{
		"hostname":        {hostname, "hostname\nend\n", "hostname"},
		"vlan header":     {vlans, "vlan x by port\nend\n", "vlan x by port"},
		"vlan tagged":     {vlans, "vlan 10 by port\n tagged\nend\n", "tagged"},
		"vlan untagged":   {vlans, "vlan 10 by port\n untagged \nend\n", "untagged"},
		"management-vlan": {vlans, "vlan 30 by port\n management-vlan 30\nend\n", "management-vlan 30"},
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
