package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestValidateHostname(t *testing.T) {
	tests := map[string]struct {
		value   string
		wantErr bool
		errMsg  string
	}{
		"simple": {
			value:   "icx00",
			wantErr: false,
		},
		"with dot": {
			value:   "core-rtr-01.internal",
			wantErr: false,
		},
		"with underscore": {
			value:   "switch_1",
			wantErr: false,
		},
		"with hyphens": {
			value:   "core-rtr-01",
			wantErr: false,
		},
		"single character": {
			value:   "a",
			wantErr: false,
		},
		"max length": {
			value:   strings.Repeat("a", 63),
			wantErr: false,
		},
		"empty": {
			value:   "",
			wantErr: true,
			errMsg:  "must not be empty",
		},
		"too long": {
			value:   strings.Repeat("a", 64),
			wantErr: true,
			errMsg:  "63 characters or fewer",
		},
		"leading hyphen": {
			value:   "-icx00",
			wantErr: true,
			errMsg:  "start and end with an alphanumeric",
		},
		"leading dot": {
			value:   ".icx00",
			wantErr: true,
			errMsg:  "start and end with an alphanumeric",
		},
		"trailing hyphen": {
			value:   "icx00-",
			wantErr: true,
			errMsg:  "start and end with an alphanumeric",
		},
		"space": {
			value:   "idf 02",
			wantErr: true,
			errMsg:  "start and end with an alphanumeric",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			checkDiags(t, stringDiags(stringFunc{check: validateHostname}, "hostname", tc.value), tc.wantErr, tc.errMsg)
		})
	}
}

func TestHostnameResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_hostname", map[string]tftypes.Value{"id": tfString("whatever")})
	if got == nil {
		t.Fatal("hostname removed from state; the fixture sets one")
	}
	if asString(t, got["hostname"]) != "icx00" || asString(t, got["id"]) != "icx00" {
		t.Fatalf("state = %v, want icx00", got)
	}
}

func TestHostnameResourceReadAbsent(t *testing.T) {
	ts := newTestServer(t, icx00Without(t, "hostname "))
	if got := ts.read("fastiron_hostname", map[string]tftypes.Value{"id": tfString("icx00")}); got != nil {
		t.Fatalf("state = %v, want the resource removed", got)
	}
}

func TestHostnameResourceReadIncompleteConfig(t *testing.T) {
	f := fixtureSwitch(t)
	f.shows["show running-config"] = strings.Split(f.shows["show running-config"], "hostname")[0]
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_hostname")
	resp, err := ts.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:     "fastiron_hostname",
		CurrentState: ts.object(ot, map[string]tftypes.Value{"id": tfString("icx00")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Diagnostics) == 0 {
		t.Fatal("a truncated running config must be an error, not an absent hostname")
	}
}

func TestHostnameResourceCreateAndUpdate(t *testing.T) {
	f := icx00Without(t, "hostname ")
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_hostname")

	plan := ts.object(ot, map[string]tftypes.Value{"hostname": tfString("sw1"), "id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	resp := ts.apply("fastiron_hostname", nil, plan)
	failOnDiags(t, "create", resp.Diagnostics)
	if got := strings.Join(f.config, "|"); got != "hostname sw1" {
		t.Fatalf("sent %q, want hostname sw1", got)
	}
	state := ts.attrs(ot, resp.NewState)
	if asString(t, state["id"]) != "sw1" {
		t.Fatalf("state = %v", state)
	}

	plan = ts.object(ot, map[string]tftypes.Value{"hostname": tfString("sw2"), "id": tfString("sw1")})
	resp = ts.apply("fastiron_hostname", resp.NewState, plan)
	failOnDiags(t, "update", resp.Diagnostics)
	if got := f.config[len(f.config)-1]; got != "hostname sw2" {
		t.Fatalf("last config = %q, want hostname sw2", got)
	}
	if got := ts.read("fastiron_hostname", map[string]tftypes.Value{"id": tfString("sw2")}); asString(t, got["hostname"]) != "sw2" {
		t.Fatalf("read back %v, want sw2", got)
	}
}

func TestHostnameResourceDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_hostname")
	prior := ts.object(ot, map[string]tftypes.Value{"hostname": tfString("icx00"), "id": tfString("icx00")})
	resp := ts.apply("fastiron_hostname", prior, ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := strings.Join(f.config, "|"); got != "no hostname" {
		t.Fatalf("sent %q, want no hostname", got)
	}
}

func TestHostnameResourceDeleteAlreadyGone(t *testing.T) {
	f := icx00Without(t, "hostname ")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_hostname")
	prior := ts.object(ot, map[string]tftypes.Value{"hostname": tfString("icx00"), "id": tfString("icx00")})
	resp := ts.apply("fastiron_hostname", prior, ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if len(f.config) != 0 {
		t.Fatalf("sent %v, want nothing: the hostname was already gone", f.config)
	}
}

func TestHostnameResourceDeleteNotApplied(t *testing.T) {
	// A switch that accepts "no hostname" but keeps the name must fail
	// the delete, so state does not claim the hostname is gone.
	f := fixtureSwitch(t)
	emulate(f, "no hostname")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_hostname")
	prior := ts.object(ot, map[string]tftypes.Value{"hostname": tfString("icx00"), "id": tfString("icx00")})
	resp := ts.apply("fastiron_hostname", prior, ts.null(ot))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("delete succeeded though the hostname is still set")
	}
}

// Through plan and apply, as Terraform runs it: the id is the hostname,
// so a rename must not plan the old id.
func TestHostnameResourcePlanUpdate(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_hostname")
	prior := ts.object(ot, map[string]tftypes.Value{"hostname": tfString("icx00"), "id": tfString("icx00")})
	config := ts.object(ot, map[string]tftypes.Value{"hostname": tfString("icx01"), "id": tftypes.NewValue(tftypes.String, nil)})
	if got := ts.planApply("fastiron_hostname", prior, config); asString(t, got["id"]) != "icx01" {
		t.Fatalf("state = %v, want id icx01", got)
	}
}
