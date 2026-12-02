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

func managerOf(t *testing.T, f *fakeSwitch) client.ManagerConfig {
	t.Helper()
	c, err := client.ParseRunningConfigManager(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func tfIntList(vals ...int64) tftypes.Value {
	if vals == nil {
		return tftypes.NewValue(tftypes.List{ElementType: tftypes.Number}, nil)
	}
	elems := make([]tftypes.Value, len(vals))
	for i, v := range vals {
		elems[i] = tfInt(v)
	}
	return tftypes.NewValue(tftypes.List{ElementType: tftypes.Number}, elems)
}

// managerVals is a fastiron_manager object; nil bools are unset, "" host
// is unset.
func managerVals(id tftypes.Value, enabled, registrar *bool, host string, ports ...int64) map[string]tftypes.Value {
	v := map[string]tftypes.Value{
		"id": id, "enabled": tftypes.NewValue(tftypes.Bool, nil), "registrar": tftypes.NewValue(tftypes.Bool, nil),
		"registrar_host": tftypes.NewValue(tftypes.String, nil), "port_list": tfIntList(ports...),
	}
	if enabled != nil {
		v["enabled"] = tfBool(*enabled)
	}
	if registrar != nil {
		v["registrar"] = tfBool(*registrar)
	}
	if host != "" {
		v["registrar_host"] = tfString(host)
	}
	return v
}

func icx00Manager(ts *testServer, ot tftypes.Type) *tfprotov6.DynamicValue {
	return ts.object(ot, managerVals(tfString(managerID), &yes, &yes, "", 987))
}

func TestManagerResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_manager", managerVals(tfString(managerID), &no, &no, ""))
	if !asBool(t, got["enabled"]) || !asBool(t, got["registrar"]) || !got["registrar_host"].IsNull() || !got["port_list"].Equal(tfIntList(987)) {
		t.Fatalf("state = %v", got)
	}
}

func TestManagerResourceAdoptUnchanged(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_manager")
	ts.planApply("fastiron_manager", ts.null(ot), ts.object(ot, managerVals(nullID, nil, &yes, "", 987)))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestManagerResourcePorts(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_manager")
	ts.planApply("fastiron_manager", icx00Manager(ts, ot), ts.object(ot, managerVals(nullID, nil, &yes, "r.example.net", 987, 4443)))
	want := "manager disable\nmanager registrar r.example.net\nno manager port-list 987\nmanager port-list 987 4443\nno manager disable"
	if strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := managerOf(t, f); !reflect.DeepEqual(got, client.ManagerConfig{Registrar: true, RegistrarHost: "r.example.net", PortList: []int{987, 4443}}) {
		t.Fatalf("switch has %v", got)
	}
}

// Without the disable wrap the emulated switch refuses the port list,
// as icx00 does; the refusal must fail the apply.
func TestManagerPortListRefused(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "manager disable")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_manager")
	resp := ts.apply("fastiron_manager", icx00Manager(ts, ot), ts.object(ot, managerVals(tfString(managerID), &yes, &yes, "", 443)))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "unable to configure") {
		t.Fatalf("diagnostics = %v, want the refusal", resp.Diagnostics)
	}
}

func TestManagerResourceDisableAndDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_manager")
	ts.planApply("fastiron_manager", icx00Manager(ts, ot), ts.object(ot, managerVals(nullID, &no, &no, "", 987)))
	if want := "manager disable\nno manager registrar"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	resp := ts.apply("fastiron_manager", ts.object(ot, managerVals(tfString(managerID), &no, &no, "", 987)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := managerOf(t, f); !reflect.DeepEqual(got, client.ManagerConfig{}) {
		t.Fatalf("switch has %v after delete", got)
	}
}

func TestManagerHostNeedsRegistrar(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	ot := ts.resourceType("fastiron_manager")
	resp, err := ts.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: "fastiron_manager",
		Config:   ts.object(ot, managerVals(nullID, nil, &no, "r.example.net")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Summary, "needs registrar") {
		t.Fatalf("diagnostics = %v", resp.Diagnostics)
	}
}
