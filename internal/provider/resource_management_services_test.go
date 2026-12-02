package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func servicesOf(t *testing.T, f *fakeSwitch) client.ManagementServices {
	t.Helper()
	m, err := client.ParseRunningConfigManagementServices(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func servicesVals(id tftypes.Value, telnet, http, https bool) map[string]tftypes.Value {
	return map[string]tftypes.Value{"id": id, "telnet": tfBool(telnet), "http": tfBool(http), "https": tfBool(https)}
}

func TestManagementServicesResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_management_services", servicesVals(tfString(managementServicesID), true, true, true))
	if asBool(t, got["telnet"]) || !asBool(t, got["http"]) || asBool(t, got["https"]) {
		t.Fatalf("state = %v, want telnet off, http on, https off", got)
	}
}

func TestManagementServicesResourceAdoptUnchanged(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_services")
	cfg := map[string]tftypes.Value{
		"id": nullID, "telnet": tfBool(false),
		"http": tftypes.NewValue(tftypes.Bool, nil), "https": tftypes.NewValue(tftypes.Bool, nil),
	}
	ts.planApply("fastiron_management_services", ts.null(ot), ts.object(ot, cfg))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestManagementServicesResourceUpdate(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_services")
	prior := ts.object(ot, servicesVals(tfString(managementServicesID), false, true, false))
	ts.planApply("fastiron_management_services", prior, ts.object(ot, servicesVals(nullID, false, false, true)))
	if want := "no web-management http\nweb-management https"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := servicesOf(t, f); got != (client.ManagementServices{HTTPS: true}) {
		t.Fatalf("switch has %+v", got)
	}
}

func TestManagementServicesResourceDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_services")
	resp := ts.apply("fastiron_management_services", ts.object(ot, servicesVals(tfString(managementServicesID), false, true, false)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if strings.Join(f.config, "|") != "telnet server" {
		t.Fatalf("sent %q, want telnet server", f.config)
	}
	rc := f.shows["show running-config"]
	if got := servicesOf(t, f); got != client.DefaultManagementServices || strings.Contains(rc, "telnet server") {
		t.Fatalf("switch has %+v after delete", got)
	}
}

func TestManagementServicesResourceNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "web-management https")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_management_services")
	resp := ts.apply("fastiron_management_services", ts.object(ot, servicesVals(tfString(managementServicesID), false, true, false)),
		ts.object(ot, servicesVals(tfString(managementServicesID), false, true, true)))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("update succeeded though HTTPS stayed off")
	}
}
