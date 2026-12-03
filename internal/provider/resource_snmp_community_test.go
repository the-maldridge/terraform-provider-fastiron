package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func communities(t *testing.T, f *fakeSwitch) map[string]int {
	t.Helper()
	c, err := client.ParseRunningConfigSNMPCommunities(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSNMPCommunityLifecycle(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_snmp_community")
	cfg := func(c, a string) map[string]tftypes.Value {
		return map[string]tftypes.Value{"id": nullID, "community": tfString(c), "access": tfString(a)}
	}
	one := ts.planApply("fastiron_snmp_community", ts.null(ot), ts.object(ot, cfg("s3cret", "ro")))
	two := ts.planApply("fastiron_snmp_community", ts.null(ot), ts.object(ot, cfg("other", "ro")))
	if got := communities(t, f); got["ro"] != 2 {
		t.Fatalf("switch has %v", got)
	}
	if id := asString(t, one["id"]); len(id) != 16 || id == asString(t, two["id"]) || strings.Contains(id, "s3cret") {
		t.Fatalf("ids %v %v", one["id"], two["id"])
	}
	if strings.Contains(f.shows["show running-config"], "s3cret") {
		t.Fatal("emulator printed the community")
	}

	// Removing one leaves the other.
	f.config = nil
	resp := ts.apply("fastiron_snmp_community", ts.object(ot, one), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if strings.Join(f.config, "|") != "no snmp-server community s3cret ro" || communities(t, f)["ro"] != 1 {
		t.Fatalf("sent %q, switch has %v", f.config, communities(t, f))
	}
	if got := ts.read("fastiron_snmp_community", two); got == nil {
		t.Fatal("remaining community read as gone")
	}
	resp = ts.apply("fastiron_snmp_community", ts.object(ot, two), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := ts.read("fastiron_snmp_community", two); got != nil {
		t.Fatalf("read %v with no ro community", got)
	}
}

// Errors may quote the refused line; the community never reaches a
// diagnostic.
func TestSNMPCommunityErrorsScrubbed(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_snmp_community")
	state := map[string]tftypes.Value{"id": tfString("0123456789abcdef"), "community": tfString("s3cret"), "access": tfString("rw")}
	// The switch has an rw community, but not this one.
	f.shows["show running-config"] = strings.Replace(f.shows["show running-config"], "hostname icx00\n", "hostname icx00\nsnmp-server community ..... rw\n", 1)
	resp := ts.apply("fastiron_snmp_community", ts.object(ot, state), ts.null(ot))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("delete of a missing community succeeded")
	}
	for _, d := range resp.Diagnostics {
		if strings.Contains(d.Summary+d.Detail, "s3cret") {
			t.Errorf("diagnostic quotes the community: %s", d.Detail)
		}
	}
	if got := redactConfig(client.BuildSNMPCommunity("s3cret", "rw")); strings.Contains(got, "s3cret") {
		t.Errorf("redacted to %q", got)
	}
}
