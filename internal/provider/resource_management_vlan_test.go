package provider

import (
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// managementOf returns the management VLAN of f's running config.
func managementOf(t *testing.T, f *fakeSwitch) int {
	t.Helper()
	vlans, err := client.ParseRunningConfigVLANs(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	id, err := client.ManagementVLAN(vlans)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestManagementVLANResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_management_vlan", map[string]tftypes.Value{"id": tfString("whatever")})
	if got == nil {
		t.Fatal("management VLAN removed from state; the fixture sets one")
	}
	if asString(t, got["id"]) != "30" {
		t.Fatalf("state = %v, want VLAN 30", got)
	}
	var n *big.Float
	if err := got["vlan_id"].As(&n); err != nil || n.Cmp(big.NewFloat(30)) != 0 {
		t.Fatalf("vlan_id = %v, want 30", got["vlan_id"])
	}
}

func TestManagementVLANResourceReadAbsent(t *testing.T) {
	ts := newTestServer(t, icx00Without(t, " management-vlan"))
	if got := ts.read("fastiron_management_vlan", map[string]tftypes.Value{"id": tfString("30")}); got != nil {
		t.Fatalf("state = %v, want the resource removed", got)
	}
}

func TestManagementVLANResourceCreate(t *testing.T) {
	f := icx00Without(t, " management-vlan")
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	plan := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	resp := ts.apply("fastiron_management_vlan", nil, plan)
	failOnDiags(t, "create", resp.Diagnostics)
	if got := strings.Join(f.config, "|"); got != "vlan 30\nmanagement-vlan\nexit" {
		t.Fatalf("sent %q", got)
	}
	if got := managementOf(t, f); got != 30 {
		t.Fatalf("management VLAN = %d, want 30", got)
	}
	if state := ts.attrs(ot, resp.NewState); asString(t, state["id"]) != "30" {
		t.Fatalf("state = %v", state)
	}
}

func TestManagementVLANResourceCreateAlreadySet(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	plan := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	resp := ts.apply("fastiron_management_vlan", nil, plan)
	failOnDiags(t, "create", resp.Diagnostics)
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing: VLAN 30 is already the management VLAN", f.config)
	}
}

// Moving the mark works whether the switch moves it by itself or leaves
// the old VLAN marked too, and marks the new VLAN before unmarking the
// old one.
func TestManagementVLANResourceUpdate(t *testing.T) {
	for _, moves := range []bool{false, true} {
		f := fixtureSwitch(t)
		f.managementMoves = moves
		emulate(f)
		ts := newTestServer(t, f)
		ot := ts.resourceType("fastiron_management_vlan")
		prior := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tfString("30")})
		plan := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(10), "id": tfString("30")})
		resp := ts.apply("fastiron_management_vlan", prior, plan)
		failOnDiags(t, "update", resp.Diagnostics)
		want := []string{"vlan 10\nmanagement-vlan\nexit"}
		if !moves {
			want = append(want, "vlan 30\nno management-vlan\nexit")
		}
		if got := strings.Join(f.config, "|"); got != strings.Join(want, "|") {
			t.Fatalf("moves=%v: sent %q, want %q", moves, got, want)
		}
		if got := managementOf(t, f); got != 10 {
			t.Fatalf("moves=%v: management VLAN = %d, want 10", moves, got)
		}
		if state := ts.attrs(ot, resp.NewState); asString(t, state["id"]) != "10" {
			t.Fatalf("moves=%v: state = %v", moves, state)
		}
	}
}

func TestManagementVLANResourceMissingVLAN(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	plan := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(40), "id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	resp := ts.apply("fastiron_management_vlan", nil, plan)
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "VLAN 40 does not exist") {
		t.Fatalf("diagnostics = %v, want VLAN 40 does not exist", resp.Diagnostics)
	}
	if len(f.config) != 0 {
		t.Fatalf("sent %q; \"vlan 40\" would create the VLAN", f.config)
	}
}

func TestManagementVLANResourceNotApplied(t *testing.T) {
	f := icx00Without(t, " management-vlan")
	emulate(f, "management-vlan")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	plan := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	resp := ts.apply("fastiron_management_vlan", nil, plan)
	if len(resp.Diagnostics) == 0 {
		t.Fatal("create succeeded though the switch did not mark the VLAN")
	}
}

func TestManagementVLANResourceDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	prior := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tfString("30")})
	resp := ts.apply("fastiron_management_vlan", prior, ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := strings.Join(f.config, "|"); got != "vlan 30\nno management-vlan\nexit" {
		t.Fatalf("sent %q", got)
	}
	if got := managementOf(t, f); got != 0 {
		t.Fatalf("management VLAN = %d after delete, want none", got)
	}
}

func TestManagementVLANResourceDeleteAlreadyGone(t *testing.T) {
	f := icx00Without(t, " management-vlan")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	prior := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tfString("30")})
	resp := ts.apply("fastiron_management_vlan", prior, ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if len(f.config) != 0 {
		t.Fatalf("sent %v, want nothing", f.config)
	}
}

func TestManagementVLANResourceDeleteNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "no management-vlan")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_vlan")
	prior := ts.object(ot, map[string]tftypes.Value{"vlan_id": tfInt(30), "id": tfString("30")})
	resp := ts.apply("fastiron_management_vlan", prior, ts.null(ot))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("delete succeeded though VLAN 30 is still marked")
	}
}
