package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func TestValidatePortName(t *testing.T) {
	for _, ok := range []string{"x", "Uplink to core", "edge0 sfp-sfpplus4", strings.Repeat("a", 64), "a/b:c(1)"} {
		if err := validatePortName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", " x", "x ", "what?", `say "hi"`, strings.Repeat("a", 65), "tab\there", "naïve"} {
		if validatePortName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// ifaceConfig is a fastiron_interface configuration; name nil leaves
// it unset.
func ifaceConfig(port string, name *string, enabled, trust *bool) map[string]tftypes.Value {
	v := map[string]tftypes.Value{
		"id":                  tftypes.NewValue(tftypes.String, nil),
		"port":                tfString(port),
		"name":                tftypes.NewValue(tftypes.String, nil),
		"enabled":             tftypes.NewValue(tftypes.Bool, nil),
		"dhcp_snooping_trust": tftypes.NewValue(tftypes.Bool, nil),
		"speed":               tftypes.NewValue(tftypes.String, nil),
	}
	if name != nil {
		v["name"] = tfString(*name)
	}
	if enabled != nil {
		v["enabled"] = tfBool(*enabled)
	}
	if trust != nil {
		v["dhcp_snooping_trust"] = tfBool(*trust)
	}
	return v
}

// ifaceState is a full fastiron_interface state.
func ifaceState(port, name string, enabled, trust bool) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id": tfString(port), "port": tfString(port), "name": tfString(name),
		"enabled": tfBool(enabled), "dhcp_snooping_trust": tfBool(trust),
		"speed": tftypes.NewValue(tftypes.String, nil),
	}
}

func interfaceOf(t *testing.T, f *fakeSwitch, port string) client.InterfaceConfig {
	t.Helper()
	ifaces, err := client.ParseRunningConfigInterfaces(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := ifaces[port]; ok {
		return c
	}
	return client.InterfaceConfig{Port: port}
}

func TestInterfaceResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_interface", ifaceState("1/3/1", "", true, false))
	if !asBool(t, got["dhcp_snooping_trust"]) || !asBool(t, got["enabled"]) || asString(t, got["name"]) != "" {
		t.Fatalf("1/3/1 = %v, want trusted, enabled, unnamed", got)
	}
	got = ts.read("fastiron_interface", ifaceState("1/1/4", "x", false, true))
	if asBool(t, got["dhcp_snooping_trust"]) || !asBool(t, got["enabled"]) || asString(t, got["name"]) != "" {
		t.Fatalf("1/1/4 = %v, want the defaults", got)
	}
}

func TestInterfaceResourceCreateAndUpdate(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_interface")
	name, off, on := "Lab bench", false, true

	got := ts.planApply("fastiron_interface", ts.null(ot), ts.object(ot, ifaceConfig("1/1/4", &name, &off, &on)))
	if want := "interface ethernet 1/1/4\nport-name Lab bench\ndisable\ndhcp snooping trust\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if asString(t, got["id"]) != "1/1/4" {
		t.Fatalf("state = %v", got)
	}
	if c := interfaceOf(t, f, "1/1/4"); c != (client.InterfaceConfig{Port: "1/1/4", Name: name, Disabled: true, DHCPSnoopingTrust: true}) {
		t.Fatalf("switch has %+v", c)
	}

	// Leaving everything unset returns the port to its defaults.
	f.config = nil
	prior := ts.object(ot, ifaceState("1/1/4", name, false, true))
	ts.planApply("fastiron_interface", prior, ts.object(ot, ifaceConfig("1/1/4", nil, nil, nil)))
	if want := "interface ethernet 1/1/4\nno port-name\nenable\nno dhcp snooping trust\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if strings.Contains(f.shows["show running-config"], "interface ethernet 1/1/4") {
		t.Fatal("the emulated block should be gone with the port at its defaults")
	}
}

func TestInterfaceResourceAdoptsUnchanged(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_interface")
	on := true
	ts.planApply("fastiron_interface", ts.null(ot), ts.object(ot, ifaceConfig("1/3/1", nil, nil, &on)))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing: 1/3/1 is already trusted", f.config)
	}
}

func TestInterfaceResourceDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_interface")
	resp := ts.apply("fastiron_interface", ts.object(ot, ifaceState("1/3/1", "", true, true)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if want := "interface ethernet 1/3/1\nno dhcp snooping trust\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if c := interfaceOf(t, f, "1/3/1"); c != (client.InterfaceConfig{Port: "1/3/1"}) {
		t.Fatalf("switch has %+v after delete", c)
	}
}

func TestInterfaceResourceNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "disable")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_interface")
	off := false
	plan := ts.object(ot, ifaceConfig("1/1/4", nil, &off, nil))
	pr, err := ts.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: "fastiron_interface", PriorState: ts.null(ot), ProposedNewState: plan, Config: plan,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := ts.apply("fastiron_interface", nil, pr.PlannedState)
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "reads back") {
		t.Fatalf("diagnostics = %v, want a read-back failure", resp.Diagnostics)
	}
}

func TestInterfaceResourceImport(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	resp, err := ts.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
		TypeName: "fastiron_interface", ID: "01/3/1",
	})
	if err != nil {
		t.Fatal(err)
	}
	failOnDiags(t, "import", resp.Diagnostics)
	ot := ts.resourceType("fastiron_interface")
	st := ts.attrs(ot, resp.ImportedResources[0].State)
	if asString(t, st["id"]) != "1/3/1" || asString(t, st["port"]) != "1/3/1" {
		t.Fatalf("imported %v", st)
	}
}

// An SFP+ port forced to 1G, then back to its default.
func TestInterfaceResourceSpeed(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_interface")
	cfg := ifaceConfig("1/3/2", nil, nil, nil)
	cfg["speed"] = tfString("1000-full")
	got := ts.planApply("fastiron_interface", ts.null(ot), ts.object(ot, cfg))
	if want := "interface ethernet 1/3/2\nspeed-duplex 1000-full\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if asString(t, got["speed"]) != "1000-full" || interfaceOf(t, f, "1/3/2").Speed != "1000-full" {
		t.Fatalf("state %v, switch %+v", got, interfaceOf(t, f, "1/3/2"))
	}
	if r := ts.read("fastiron_interface", got); asString(t, r["speed"]) != "1000-full" {
		t.Fatalf("read back %v", r)
	}

	f.config = nil
	got = ts.planApply("fastiron_interface", ts.object(ot, got), ts.object(ot, ifaceConfig("1/3/2", nil, nil, nil)))
	if want := "interface ethernet 1/3/2\nno speed-duplex 1000-full\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if !got["speed"].IsNull() || interfaceOf(t, f, "1/3/2").Speed != "" {
		t.Fatalf("state %v, switch %+v; want the default", got, interfaceOf(t, f, "1/3/2"))
	}
}
