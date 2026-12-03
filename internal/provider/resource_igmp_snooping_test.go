package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func igmpOf(t *testing.T, f *fakeSwitch, vlan int) client.IGMPConfig {
	t.Helper()
	all, err := client.ParseRunningConfigIGMP(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return all[vlan]
}

func igmpVals(id tftypes.Value, vlan int64, mode string, version tftypes.Value) map[string]tftypes.Value {
	return map[string]tftypes.Value{"id": id, "vlan_id": tfInt(vlan), "mode": tfString(mode), "version": version}
}

var nullInt = tftypes.NewValue(tftypes.Number, nil)

func TestIGMPSnoopingLifecycle(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_igmp_snooping")

	ts.planApply("fastiron_igmp_snooping", ts.null(ot), ts.object(ot, igmpVals(nullID, 25, "passive", tfInt(3))))
	if want := "vlan 25\nmulticast version 3\nmulticast passive\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := igmpOf(t, f, 25); got != (client.IGMPConfig{VLAN: 25, Mode: "passive", Version: 3}) {
		t.Fatalf("switch has %+v", got)
	}
	state := igmpVals(tfString("25"), 25, "passive", tfInt(3))
	if got := ts.read("fastiron_igmp_snooping", state); asString(t, got["mode"]) != "passive" || !got["version"].Equal(tfInt(3)) {
		t.Fatalf("read %v", got)
	}

	f.config = nil
	ts.planApply("fastiron_igmp_snooping", ts.object(ot, state), ts.object(ot, igmpVals(nullID, 25, "active", nullInt)))
	if want := "vlan 25\nno multicast version 3\nno multicast passive\nmulticast active\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}

	f.config = nil
	resp := ts.apply("fastiron_igmp_snooping", ts.object(ot, igmpVals(tfString("25"), 25, "active", nullInt)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := igmpOf(t, f, 25); got != (client.IGMPConfig{VLAN: 25}) || strings.Join(f.config, "|") != "vlan 25\nno multicast active\nexit" {
		t.Fatalf("switch has %+v, sent %q", got, f.config)
	}
	if got := ts.read("fastiron_igmp_snooping", state); got != nil {
		t.Fatalf("read %v with snooping off", got)
	}
}

func TestIGMPSnoopingMissingVLAN(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_igmp_snooping")
	resp := ts.apply("fastiron_igmp_snooping", ts.null(ot), ts.object(ot, igmpVals(nullID, 40, "passive", nullInt)))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "does not exist") || len(f.config) != 0 {
		t.Fatalf("diagnostics %v, sent %q", resp.Diagnostics, f.config)
	}
	// Deleting from a VLAN that has gone is not an error.
	resp = ts.apply("fastiron_igmp_snooping", ts.object(ot, igmpVals(tfString("40"), 40, "passive", nullInt)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
}

func TestIGMPSnoopingNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "multicast passive")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_igmp_snooping")
	resp := ts.apply("fastiron_igmp_snooping", ts.null(ot), ts.object(ot, igmpVals(nullID, 25, "passive", nullInt)))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "reads back") {
		t.Fatalf("diagnostics %v", resp.Diagnostics)
	}
}
