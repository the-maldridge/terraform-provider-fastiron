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
	users := func(s string) error { _, err := ParseShowUsers(s); return err }
	manager := func(s string) error { _, err := ParseRunningConfigManager(s); return err }
	lags := func(s string) error { _, err := ParseRunningConfigLAGs(s); return err }
	stp := func(s string) error { _, err := ParseRunningConfigSTP(s); return err }
	enpw := func(s string) error { _, err := ParseRunningConfigEnablePassword(s); return err }
	ntp := func(s string) error { _, err := ParseRunningConfigNTP(s); return err }
	snmp := func(s string) error { _, err := ParseRunningConfigSNMPCommunities(s); return err }
	igmp := func(s string) error { _, err := ParseRunningConfigIGMP(s); return err }
	usersHeader := "Username                                        Password                           Encrypt   Priv Status   Expire Time\n"

	tests := map[string]struct {
		parse func(string) error
		cfg   string
		line  string
	}{
		"hostname":               {hostname, "hostname\nend\n", "hostname"},
		"vlan header":            {vlans, "vlan x by port\nend\n", "vlan x by port"},
		"vlan tagged":            {vlans, "vlan 10 by port\n tagged\nend\n", "tagged"},
		"vlan untagged":          {vlans, "vlan 10 by port\n untagged \nend\n", "untagged"},
		"interface header":       {ifaces, "interface ethernet 1/3\nend\n", "interface ethernet 1/3"},
		"interface port-name":    {ifaces, "interface ethernet 1/3/1\n port-name\nend\n", "port-name"},
		"users row cut":          {users, usersHeader + "super                                           $1$y2Ri\n", "$1$y2Ri"},
		"users hash cut":         {users, usersHeader + "super                                           $1$abcdefgh$0123 enabled   0    enabled  Never\n", "$1$abcdefgh$0123"},
		"manager registrar cut":  {manager, "manager regis\nend\n", "manager regis"},
		"manager port-list cut":  {manager, "manager port-list 98x\nend\n", "manager port-list 98x"},
		"manager port-list bare": {manager, "manager port-list\nend\n", "manager port-list"},
		"lag header cut":         {lags, "lag up stat\nend\n", "lag up stat"},
		"lag ports cut":          {lags, "lag up static id 5\n por\nend\n", "por"},
		"vlan lag cut":           {vlans, "vlan 10 by port\n untagged ethe 1/1/4 lag\nend\n", "lag"},
		"igmp mode cut":          {igmp, "vlan 25 by port\n multicast pass\nend\n", "multicast pass"},
		"igmp version cut":       {igmp, "vlan 25 by port\n multicast version\nend\n", "multicast version"},
		"igmp version bad":       {igmp, "vlan 25 by port\n multicast version 1\nend\n", "multicast version 1"},
		"snmp access cut":        {snmp, "snmp-server community ..... r\nend\n", "snmp-server community ..... r"},
		"snmp keyword cut":       {snmp, "snmp-server commun\nend\n", "snmp-server commun"},
		"timezone cut":           {ntp, "clock timezone us Pac\nend\n", "clock timezone us Pac"},
		"timezone zone missing":  {ntp, "clock timezone us\nend\n", "clock timezone us"},
		"summer-time cut":        {ntp, "clock summer-ti\nend\n", "clock summer-ti"},
		"ntp server cut":         {ntp, "ntp\n serv\nend\n", "serv"},
		"enable password cut":    {enpw, "enable aaa console\nenable super-user-pass\nend\n", "enable super-user-pass"},
		"stp priority cut":       {stp, "vlan 10 by port\n spanning-tree priority 40x\nend\n", "spanning-tree priority 40x"},
		"stp keyword cut":        {stp, "vlan 10 by port\n spanning-tree 802-1\nend\n", "spanning-tree 802-1"},
		"stp port cut":           {stp, "vlan 10 by port\n spanning-tree ethe 1/1/11 prio\nend\n", "spanning-tree ethe 1/1/11 prio"},
		"interface stp cut":      {ifaces, "interface ethernet 1/1/11\n stp-bpdu\nend\n", "stp-bpdu"},
		"aaa login empty":        {aaa, "aaa authentication login default\nend\n", "aaa authentication login default"},
		"aaa login cut":          {aaa, "aaa authentication login default loc\nend\n", "loc"},
		"aaa web cut":            {aaa, "aaa authentication web-server default radius lo\nend\n", "radius lo"},
		"dhcp snooping vlan":     {snooping, "ip dhcp snooping vlan\nend\n", "ip dhcp snooping vlan"},
		"interface speed":        {ifaces, "interface ethernet 1/3/2\n speed-duplex\nend\n", "speed-duplex"},
		"interface dhcp":         {ifaces, "interface ethernet 1/3/1\n dhcp snooping tr\nend\n", "dhcp snooping tr"},
		"management-vlan":        {vlans, "vlan 30 by port\n management-vlan 30\nend\n", "management-vlan 30"},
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
