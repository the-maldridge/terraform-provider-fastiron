package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func lagVals(id tftypes.Value, name, typ string, lagID int64, ports ...string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id": id, "name": tfString(name), "type": tfString(typ), "lag_id": tfInt(lagID), "ports": tfStringSet(ports...),
	}
}

func lagsOf(t *testing.T, f *fakeSwitch) map[string]client.LAGConfig {
	t.Helper()
	l, err := client.ParseRunningConfigLAGs(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func interfacesOf(t *testing.T, f *fakeSwitch) map[string]client.InterfaceConfig {
	t.Helper()
	i, err := client.ParseRunningConfigInterfaces(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// TestLAGResourceLifecycle creates a LAG on two ports untagged in VLAN
// 10, shrinks it and deletes it, as tried by hand on icx00.
func TestLAGResourceLifecycle(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_lag")

	ts.planApply("fastiron_lag", ts.null(ot), ts.object(ot, lagVals(nullID, "up", "dynamic", 5, "1/1/9", "1/1/10")))
	if want := "lag up dynamic id 5\nports ethe 1/1/9 to 1/1/10\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	v10 := vlansOf(t, f)[10]
	if !reflect.DeepEqual(v10.UntaggedLAGs, []int{5}) || strings.Contains(strings.Join(v10.Untagged, " "), "1/1/9") {
		t.Fatalf("vlan 10 = %+v, want lag 5 in place of 1/1/9-10", v10)
	}

	f.config = nil
	resp := ts.apply("fastiron_lag", ts.object(ot, lagVals(tfString("up"), "up", "dynamic", 5, "1/1/9", "1/1/10")),
		ts.object(ot, lagVals(tfString("up"), "up", "dynamic", 5, "1/1/10")))
	failOnDiags(t, "shrink", resp.Diagnostics)
	if len(resp.Diagnostics) != 1 || !strings.Contains(resp.Diagnostics[0].Detail, "1/1/9") {
		t.Fatalf("diagnostics = %v, want a warning about 1/1/9", resp.Diagnostics)
	}
	if !interfacesOf(t, f)["1/1/9"].Disabled {
		t.Fatal("1/1/9 is not disabled after leaving the LAG")
	}

	resp = ts.apply("fastiron_lag", ts.object(ot, lagVals(tfString("up"), "up", "dynamic", 5, "1/1/10")), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if len(lagsOf(t, f)) != 0 {
		t.Fatalf("lags left: %v", lagsOf(t, f))
	}
	v10 = vlansOf(t, f)[10]
	if v10.UntaggedLAGs != nil || !strings.Contains(strings.Join(v10.Untagged, " "), "1/1/10") {
		t.Fatalf("vlan 10 = %+v, want 1/1/10 back and no LAG", v10)
	}
	if !interfacesOf(t, f)["1/1/10"].Disabled {
		t.Fatal("1/1/10 is not disabled after the LAG was deleted")
	}
}

func TestLAGResourceAdoptAndConflicts(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_lag")
	ts.planApply("fastiron_lag", ts.null(ot), ts.object(ot, lagVals(nullID, "up", "static", 5, "1/1/9")))
	f.config = nil
	// The same LAG again is adopted without a change.
	ts.planApply("fastiron_lag", ts.null(ot), ts.object(ot, lagVals(nullID, "up", "static", 5, "1/1/9")))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
	for name, vals := range map[string]map[string]tftypes.Value{
		"other type": lagVals(tfString("up"), "up", "dynamic", 5),
		"id taken":   lagVals(tfString("down"), "down", "static", 5),
	} {
		resp := ts.apply("fastiron_lag", ts.null(ot), ts.object(ot, vals))
		if len(resp.Diagnostics) == 0 {
			t.Errorf("%s: created without an error", name)
		}
	}
}

func TestLAGResourceRead(t *testing.T) {
	f := fixtureSwitch(t)
	f.shows["show running-config"] = strings.Replace(f.shows["show running-config"], "\nvlan 1 ", "\nlag up static id 5\n ports ethe 1/1/9 to 1/1/10 \n!\nvlan 1 ", 1)
	ts := newTestServer(t, f)
	got := ts.read("fastiron_lag", lagVals(tfString("up"), "up", "dynamic", 9))
	if asString(t, got["type"]) != "static" || !got["lag_id"].Equal(tfInt(5)) || len(asStrings(t, got["ports"])) != 2 {
		t.Fatalf("state = %v", got)
	}
	if got := ts.read("fastiron_lag", lagVals(tfString("gone"), "gone", "static", 6)); got != nil {
		t.Fatalf("missing LAG read as %v", got)
	}
}

func TestVLANResourceLAGs(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	lt := ts.resourceType("fastiron_lag")
	ts.planApply("fastiron_lag", ts.null(lt), ts.object(lt, lagVals(nullID, "up", "static", 5, "1/1/9")))
	f.config = nil
	vt := ts.resourceType("fastiron_vlan")
	prior := ts.read("fastiron_vlan", map[string]tftypes.Value{"id": tfString("25"), "vlan_id": tfInt(25)})
	if !prior["tagged_lags"].Equal(tfIntSet()) {
		t.Fatalf("vlan 25 tagged_lags = %v", prior["tagged_lags"])
	}
	cfg := map[string]tftypes.Value{
		"vlan_id": tfInt(25), "name": tfString("Media"),
		"tagged_ports": tfStringSet("1/3/1", "1/3/2"), "tagged_lags": tfIntSet(5),
	}
	priorDV := ts.object(vt, prior)
	got := ts.planApply("fastiron_vlan", priorDV, ts.object(vt, cfg))
	if want := "vlan 25\ntagged lag 5\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if !got["tagged_lags"].Equal(tfIntSet(5)) || !reflect.DeepEqual(vlansOf(t, f)[25].TaggedLAGs, []int{5}) {
		t.Fatalf("state %v, switch %+v", got["tagged_lags"], vlansOf(t, f)[25])
	}
}

func TestVLANLAGBothTaggedAndUntagged(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	vt := ts.resourceType("fastiron_vlan")
	resp, err := ts.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: "fastiron_vlan",
		Config: ts.object(vt, map[string]tftypes.Value{
			"vlan_id": tfInt(20), "tagged_lags": tfIntSet(5), "untagged_lags": tfIntSet(5),
			"tagged_ports": tfStringSet(), "untagged_ports": tfStringSet(),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Summary, "LAG both") {
		t.Fatalf("diagnostics = %v", resp.Diagnostics)
	}
}

// A set holding a value not known until apply, such as
// [fastiron_lag.x.lag_id] or a port from another resource, must
// validate, not fail to convert.
func TestVLANValidateUnknownElements(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	vt := ts.resourceType("fastiron_vlan")
	unknownLAG := tftypes.NewValue(tftypes.Set{ElementType: tftypes.Number}, []tftypes.Value{tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)})
	unknownPort := tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	resp, err := ts.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: "fastiron_vlan",
		Config: ts.object(vt, map[string]tftypes.Value{
			"vlan_id": tfInt(20), "tagged_lags": unknownLAG, "untagged_lags": tfIntSet(),
			"tagged_ports": unknownPort, "untagged_ports": tfStringSet(),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v", resp.Diagnostics)
	}
}
