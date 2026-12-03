package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func ntpOf(t *testing.T, f *fakeSwitch) client.NTPConfig {
	t.Helper()
	c, err := client.ParseRunningConfigNTP(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ntpState(tz string, summer bool, servers ...string) map[string]tftypes.Value {
	return map[string]tftypes.Value{"id": tfString("ntp"), "timezone": tfString(tz), "summer_time": tfBool(summer), "servers": tfStringSet(servers...)}
}

func TestNTPResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_ntp", ntpState("us pacific", true, "a"))
	if asString(t, got["timezone"]) != "gmt gmt+00" || asBool(t, got["summer_time"]) || len(asStrings(t, got["servers"])) != 0 {
		t.Fatalf("state = %v", got)
	}
}

func TestNTPResourceLifecycle(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_ntp")

	// Adopting the defaults sends nothing.
	ts.planApply("fastiron_ntp", ts.null(ot), ts.object(ot, map[string]tftypes.Value{"id": nullID}))
	if len(f.config) != 0 {
		t.Fatalf("sent %q", f.config)
	}

	ts.planApply("fastiron_ntp", ts.object(ot, ntpState("gmt gmt+00", false)), ts.object(ot, map[string]tftypes.Value{
		"id": nullID, "timezone": tfString("us pacific"), "summer_time": tfBool(true), "servers": tfStringSet("172.16.34.1"),
	}))
	if want := "clock timezone us pacific\nclock summer-time\nntp\nserver 172.16.34.1\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := ntpOf(t, f); !reflect.DeepEqual(got, client.NTPConfig{Timezone: "us pacific", SummerTime: true, Servers: []string{"172.16.34.1"}, Block: true}) {
		t.Fatalf("switch has %+v", got)
	}
	if !strings.Contains(f.shows["show running-config"], "clock timezone us Pacific\n") {
		t.Fatal("emulator does not print the switch's case")
	}

	f.config = nil
	ts.planApply("fastiron_ntp", ts.object(ot, ntpState("us pacific", true, "172.16.34.1")), ts.object(ot, map[string]tftypes.Value{
		"id": nullID, "timezone": tfString("gmt gmt-08"), "summer_time": tfBool(true), "servers": tfStringSet("time.example.org"),
	}))
	if want := "clock timezone gmt gmt-08\nntp\nno server 172.16.34.1\nserver time.example.org\nexit"; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}

	f.config = nil
	resp := ts.apply("fastiron_ntp", ts.object(ot, ntpState("gmt gmt-08", true, "time.example.org")), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := ntpOf(t, f); !reflect.DeepEqual(got, client.NTPConfig{Timezone: client.DefaultTimezone}) {
		t.Fatalf("switch has %+v after delete (sent %q)", got, f.config)
	}
	if strings.Contains(f.shows["show running-config"], "\nntp\n") {
		t.Fatal("empty ntp block left behind")
	}
}

func TestNTPResourceNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "clock summer-time")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_ntp")
	resp := ts.apply("fastiron_ntp", ts.null(ot), ts.object(ot, ntpState("gmt gmt+00", true)))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "reads back") {
		t.Fatalf("diagnostics %v", resp.Diagnostics)
	}
}
