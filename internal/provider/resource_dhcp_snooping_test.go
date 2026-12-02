package provider

import (
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func snoopingOf(t *testing.T, f *fakeSwitch) []int {
	t.Helper()
	ids, err := client.ParseRunningConfigDHCPSnooping(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func snoopingState(ids ...int64) map[string]tftypes.Value {
	return map[string]tftypes.Value{"id": tfString(dhcpSnoopingID), "vlans": tfIntSet(ids...)}
}

func snoopingConfig(ids ...int64) map[string]tftypes.Value {
	return map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, nil), "vlans": tfIntSet(ids...)}
}

func TestDHCPSnoopingResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_dhcp_snooping", snoopingState())
	if !got["vlans"].Equal(tfIntSet(10, 15, 25)) {
		t.Fatalf("vlans = %v, want 10 15 25", got["vlans"])
	}
}

func TestDHCPSnoopingResourceReadNone(t *testing.T) {
	ts := newTestServer(t, icx00Without(t, "ip dhcp snooping vlan"))
	got := ts.read("fastiron_dhcp_snooping", snoopingState(10))
	if got == nil || !got["vlans"].Equal(tfIntSet()) {
		t.Fatalf("state = %v, want the resource kept with no VLANs", got)
	}
}

func TestDHCPSnoopingResourceAdoptUnchanged(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_dhcp_snooping")
	ts.planApply("fastiron_dhcp_snooping", ts.null(ot), ts.object(ot, snoopingConfig(25, 10, 15)))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestDHCPSnoopingResourceUpdate(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_dhcp_snooping")
	ts.planApply("fastiron_dhcp_snooping", ts.object(ot, snoopingState(10, 15, 25)), ts.object(ot, snoopingConfig(15, 30)))
	if want := "no ip dhcp snooping vlan 10\nno ip dhcp snooping vlan 25\nip dhcp snooping vlan 30"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := snoopingOf(t, f); !slices.Equal(got, []int{15, 30}) {
		t.Fatalf("switch has %v", got)
	}
}

// The switch takes a VLAN that does not exist (icx00 printed "ip dhcp
// snooping vlan 10 15 25 40" with no VLAN 40), so the resource does too.
func TestDHCPSnoopingResourceMissingVLAN(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_dhcp_snooping")
	ts.planApply("fastiron_dhcp_snooping", ts.object(ot, snoopingState(10, 15, 25)), ts.object(ot, snoopingConfig(10, 15, 25, 40)))
	if got := snoopingOf(t, f); !slices.Equal(got, []int{10, 15, 25, 40}) {
		t.Fatalf("switch has %v", got)
	}
}

func TestDHCPSnoopingResourceDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_dhcp_snooping")
	resp := ts.apply("fastiron_dhcp_snooping", ts.object(ot, snoopingState(10, 15, 25)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := snoopingOf(t, f); len(got) != 0 || strings.Contains(f.shows["show running-config"], "ip dhcp snooping vlan") {
		t.Fatalf("switch has %v after delete", got)
	}
}

func TestDHCPSnoopingResourceNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "no ip dhcp snooping vlan 25")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_dhcp_snooping")
	resp := ts.apply("fastiron_dhcp_snooping", ts.object(ot, snoopingState(10, 15, 25)), ts.object(ot, snoopingState(10, 15)))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("update succeeded though VLAN 25 kept snooping")
	}
}
