package provider

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func stpOf(t *testing.T, f *fakeSwitch, vlan int) client.STPConfig {
	t.Helper()
	all, err := client.ParseRunningConfigSTP(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return all[vlan]
}

func tfIntMap(m map[string]int64) tftypes.Value {
	vals := make(map[string]tftypes.Value, len(m))
	for k, v := range m {
		vals[k] = tfInt(v)
	}
	return tftypes.NewValue(tftypes.Map{ElementType: tftypes.Number}, vals)
}

// stpConfigVals is a configuration: set holds the attributes given, the
// rest are null.
func stpConfigVals(vlan int64, set map[string]tftypes.Value) map[string]tftypes.Value {
	v := map[string]tftypes.Value{"id": nullID, "vlan_id": tfInt(vlan)}
	for k, x := range set {
		v[k] = x
	}
	return v
}

// stpState is a full state.
func stpState(vlan int64, enabled bool, protocol string, priority int64, ports map[string]int64) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id": tfString(strconv.FormatInt(vlan, 10)), "vlan_id": tfInt(vlan),
		"enabled": tfBool(enabled), "protocol": tfString(protocol), "priority": tfInt(priority), "port_priorities": tfIntMap(ports),
	}
}

func TestSpanningTreeResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_spanning_tree", stpState(10, false, "802-1w", 1, nil))
	if !asBool(t, got["enabled"]) || asString(t, got["protocol"]) != "802-1d" || !got["priority"].Equal(tfInt(32768)) || !got["port_priorities"].Equal(tfIntMap(nil)) {
		t.Fatalf("state = %v", got)
	}
	if got := ts.read("fastiron_spanning_tree", stpState(40, true, "802-1d", 32768, nil)); got != nil {
		t.Fatalf("missing VLAN read as %v", got)
	}
}

func TestSpanningTreeResourceAdoptDefault(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_spanning_tree")
	ts.planApply("fastiron_spanning_tree", ts.null(ot), ts.object(ot, stpConfigVals(10, nil)))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestSpanningTreeResourceLifecycle(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_spanning_tree")

	// 802.1w with priorities.
	ts.planApply("fastiron_spanning_tree", ts.null(ot), ts.object(ot, stpConfigVals(25, map[string]tftypes.Value{
		"protocol": tfString("802-1w"), "priority": tfInt(8192), "port_priorities": tfIntMap(map[string]int64{"1/3/2": 64}),
	})))
	want := "vlan 25\nspanning-tree 802-1w\nspanning-tree 802-1w priority 8192\nspanning-tree 802-1w ethe 1/3/2 priority 64\nexit"
	if strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := stpOf(t, f, 25); !reflect.DeepEqual(got, client.STPConfig{VLAN: 25, Protocol: "802-1w", Priority: 8192, PortPriorities: map[string]int{"1/3/2": 64}}) {
		t.Fatalf("switch has %+v", got)
	}

	// Back to 802.1D keeping a priority: the switch resets it, so it is sent again.
	f.config = nil
	ts.planApply("fastiron_spanning_tree", ts.object(ot, stpState(25, true, "802-1w", 8192, map[string]int64{"1/3/2": 64})),
		ts.object(ot, stpConfigVals(25, map[string]tftypes.Value{"priority": tfInt(8192)})))
	if want := "vlan 25\nno spanning-tree 802-1w\nspanning-tree priority 8192\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}

	// Off.
	f.config = nil
	ts.planApply("fastiron_spanning_tree", ts.object(ot, stpState(25, true, "802-1d", 8192, nil)),
		ts.object(ot, stpConfigVals(25, map[string]tftypes.Value{"enabled": tfBool(false)})))
	if want := "vlan 25\nno spanning-tree\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}

	// Destroy puts the default back.
	f.config = nil
	resp := ts.apply("fastiron_spanning_tree", ts.object(ot, stpState(25, false, "802-1d", 32768, nil)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := stpOf(t, f, 25); !reflect.DeepEqual(got, client.DefaultSTP(25)) {
		t.Fatalf("switch has %+v after delete", got)
	}
}

func TestSpanningTreeResourceMissingVLAN(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_spanning_tree")
	resp := ts.apply("fastiron_spanning_tree", ts.null(ot), ts.object(ot, stpState(40, true, "802-1d", 4096, nil)))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "does not exist") || len(f.config) != 0 {
		t.Fatalf("diagnostics = %v, sent %q", resp.Diagnostics, f.config)
	}
}

func TestSpanningTreeResourceNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "spanning-tree priority 4096")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_spanning_tree")
	resp := ts.apply("fastiron_spanning_tree", ts.null(ot), ts.object(ot, stpState(25, true, "802-1d", 4096, nil)))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("create succeeded though the priority did not change")
	}
}

func TestSpanningTreeValidate(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	ot := ts.resourceType("fastiron_spanning_tree")
	for name, tc := range map[string]struct {
		set  map[string]tftypes.Value
		want string
	}{
		"off with priority":  {map[string]tftypes.Value{"enabled": tfBool(false), "priority": tfInt(4096)}, "without spanning tree"},
		"port not canonical": {map[string]tftypes.Value{"port_priorities": tfIntMap(map[string]int64{"1/1/01": 64})}, "1/1/1"},
		"off alone":          {map[string]tftypes.Value{"enabled": tfBool(false)}, ""},
	} {
		resp, err := ts.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: "fastiron_spanning_tree", Config: ts.object(ot, stpConfigVals(25, tc.set)),
		})
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case tc.want == "" && len(resp.Diagnostics) != 0:
			t.Errorf("%s: diagnostics %v", name, resp.Diagnostics)
		case tc.want != "" && (len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Summary+resp.Diagnostics[0].Detail, tc.want)):
			t.Errorf("%s: diagnostics %v, want %q", name, resp.Diagnostics, tc.want)
		}
	}
}

func TestInterfaceResourceSTPFlags(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_interface")
	ts.planApply("fastiron_interface", ts.null(ot), ts.object(ot, map[string]tftypes.Value{
		"port": tfString("1/1/11"), "stp_bpdu_guard": tfBool(true), "stp_admin_edge_port": tfBool(true),
	}))
	if want := "interface ethernet 1/1/11\nstp-bpdu-guard\nspanning-tree 802-1w admin-edge-port\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := interfacesOf(t, f)["1/1/11"]; !got.STPBPDUGuard || !got.STPAdminEdgePort || got.STPRootProtect {
		t.Fatalf("1/1/11 = %+v", got)
	}
}

// icx00 refuses "no spanning-tree" while 802.1w is on; the provider
// turns 802.1w off first.
func TestSpanningTreeOffFromRSTP(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_spanning_tree")
	ts.planApply("fastiron_spanning_tree", ts.null(ot), ts.object(ot, stpConfigVals(25, map[string]tftypes.Value{"protocol": tfString("802-1w")})))
	f.config = nil
	ts.planApply("fastiron_spanning_tree", ts.object(ot, stpState(25, true, "802-1w", 32768, nil)),
		ts.object(ot, stpConfigVals(25, map[string]tftypes.Value{"enabled": tfBool(false)})))
	if want := "vlan 25\nno spanning-tree 802-1w\nno spanning-tree\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if !stpOf(t, f, 25).Disabled {
		t.Fatal("spanning tree still on")
	}
}
