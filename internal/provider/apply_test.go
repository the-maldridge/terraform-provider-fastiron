package provider

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// fixtureSwitch returns a fake switch serving icx00's running config.
func fixtureSwitch(t *testing.T) *fakeSwitch {
	t.Helper()
	rc, err := os.ReadFile("../../fixtures/fastiron_icx00/running_config.cfg")
	if err != nil {
		t.Fatal(err)
	}
	return &fakeSwitch{shows: map[string]string{"show running-config": string(rc)}}
}

// icx00Without is fixtureSwitch with every running-config line that
// starts with one of prefixes removed (indentation included), so a test
// can start with a feature icx00 has configured turned off. Each prefix
// must match a line, so a re-captured fixture cannot quietly change what
// a test starts from.
func icx00Without(t *testing.T, prefixes ...string) *fakeSwitch {
	t.Helper()
	f := fixtureSwitch(t)
	used := make(map[string]bool)
	var kept []string
	for _, line := range strings.SplitAfter(f.shows["show running-config"], "\n") {
		drop := false
		for _, p := range prefixes {
			if strings.HasPrefix(line, p) {
				drop, used[p] = true, true
			}
		}
		if !drop {
			kept = append(kept, line)
		}
	}
	for _, p := range prefixes {
		if !used[p] {
			t.Fatalf("icx00 fixture has no line starting %q; update the test", p)
		}
	}
	f.shows["show running-config"] = strings.Join(kept, "")
	return f
}

// testServer is a configured provider server backed by a fake switch.
type testServer struct {
	t       *testing.T
	server  tfprotov6.ProviderServer
	schemas *tfprotov6.GetProviderSchemaResponse
}

func newTestServer(t *testing.T, f *fakeSwitch) *testServer {
	t.Helper()
	return newTestServerWith(t, f, nil)
}

// newTestServerWith is newTestServer with more provider settings.
func newTestServerWith(t *testing.T, f *fakeSwitch, extra map[string]tftypes.Value) *testServer {
	t.Helper()
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(&fastironProvider{version: "test", dial: f.dial})()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	ts := &testServer{t: t, server: server, schemas: schemas}
	vals := map[string]tftypes.Value{
		"host":     tftypes.NewValue(tftypes.String, "fake"),
		"username": tftypes.NewValue(tftypes.String, "u"),
		"password": tftypes.NewValue(tftypes.String, "p"),
		// Close the session after each operation so tests do not leave
		// idle timers running.
		"session_idle_timeout": tftypes.NewValue(tftypes.String, "0s"),
	}
	for k, v := range extra {
		vals[k] = v
	}
	cfg := ts.object(schemas.Provider.ValueType(), vals)
	resp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	failOnDiags(t, "ConfigureProvider", resp.Diagnostics)
	return ts
}

// resourceType returns the object type of a resource's state.
func (ts *testServer) resourceType(typ string) tftypes.Type {
	ts.t.Helper()
	s, ok := ts.schemas.ResourceSchemas[typ]
	if !ok {
		ts.t.Fatalf("unknown resource type %s", typ)
	}
	return s.ValueType()
}

// object builds a DynamicValue of typ with vals set and every other
// attribute null.
func (ts *testServer) object(typ tftypes.Type, vals map[string]tftypes.Value) *tfprotov6.DynamicValue {
	ts.t.Helper()
	obj := typ.(tftypes.Object)
	all := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		if v, ok := vals[name]; ok {
			all[name] = v
		} else {
			all[name] = tftypes.NewValue(at, nil)
		}
	}
	dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, all))
	if err != nil {
		ts.t.Fatal(err)
	}
	return &dv
}

// null is a null DynamicValue of typ: the planned state of a delete.
func (ts *testServer) null(typ tftypes.Type) *tfprotov6.DynamicValue {
	dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, nil))
	if err != nil {
		ts.t.Fatal(err)
	}
	return &dv
}

// apply runs ApplyResourceChange and returns its response.
func (ts *testServer) apply(typ string, prior, planned *tfprotov6.DynamicValue) *tfprotov6.ApplyResourceChangeResponse {
	ts.t.Helper()
	ot := ts.resourceType(typ)
	if prior == nil {
		prior = ts.null(ot)
	}
	resp, err := ts.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     typ,
		PriorState:   prior,
		PlannedState: planned,
		Config:       planned,
	})
	if err != nil {
		ts.t.Fatalf("ApplyResourceChange %s: %v", typ, err)
	}
	return resp
}

// planApply plans config against prior as Terraform does, applies the
// plan, and checks the result against it as Terraform does: every value
// the plan knew must come back unchanged. It returns the new state.
func (ts *testServer) planApply(typ string, prior, config *tfprotov6.DynamicValue) map[string]tftypes.Value {
	ts.t.Helper()
	ot := ts.resourceType(typ)
	pr, err := ts.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typ,
		PriorState:       prior,
		ProposedNewState: config,
		Config:           config,
	})
	if err != nil {
		ts.t.Fatalf("PlanResourceChange %s: %v", typ, err)
	}
	failOnDiags(ts.t, "plan "+typ, pr.Diagnostics)
	ar, err := ts.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     typ,
		PriorState:   prior,
		PlannedState: pr.PlannedState,
		Config:       config,
	})
	if err != nil {
		ts.t.Fatalf("ApplyResourceChange %s: %v", typ, err)
	}
	failOnDiags(ts.t, "apply "+typ, ar.Diagnostics)
	planned, got := ts.attrs(ot, pr.PlannedState), ts.attrs(ot, ar.NewState)
	for name, pv := range planned {
		if pv.IsFullyKnown() && !pv.Equal(got[name]) {
			ts.t.Fatalf("%s: inconsistent result after apply: %s was planned as %v, applied as %v", typ, name, pv, got[name])
		}
	}
	return got
}

// read runs ReadResource on a state holding only the given attributes and
// returns the new state as attribute values, or nil if the resource was
// removed.
func (ts *testServer) read(typ string, vals map[string]tftypes.Value) map[string]tftypes.Value {
	ts.t.Helper()
	ot := ts.resourceType(typ)
	resp, err := ts.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:     typ,
		CurrentState: ts.object(ot, vals),
	})
	if err != nil {
		ts.t.Fatalf("ReadResource %s: %v", typ, err)
	}
	failOnDiags(ts.t, "ReadResource "+typ, resp.Diagnostics)
	return ts.attrs(ot, resp.NewState)
}

// attrs decodes a state DynamicValue; nil means a null (removed) state.
func (ts *testServer) attrs(typ tftypes.Type, dv *tfprotov6.DynamicValue) map[string]tftypes.Value {
	ts.t.Helper()
	if dv == nil {
		return nil
	}
	raw, err := dv.Unmarshal(typ)
	if err != nil {
		ts.t.Fatal(err)
	}
	if raw.IsNull() {
		return nil
	}
	var out map[string]tftypes.Value
	if err := raw.As(&out); err != nil {
		ts.t.Fatal(err)
	}
	return out
}

func tfString(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
func tfBool(b bool) tftypes.Value     { return tftypes.NewValue(tftypes.Bool, b) }
func tfInt(n int64) tftypes.Value     { return tftypes.NewValue(tftypes.Number, n) }

func tfStringSet(vals ...string) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, tfString(v))
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elems)
}

func tfIntSet(vals ...int64) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, tfInt(v))
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.Number}, elems)
}

// asString, asBool and asStrings decode a single attribute value.
func asString(t *testing.T, v tftypes.Value) string {
	t.Helper()
	var s string
	if err := v.As(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func asBool(t *testing.T, v tftypes.Value) bool {
	t.Helper()
	var b bool
	if err := v.As(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

func asStrings(t *testing.T, v tftypes.Value) []string {
	t.Helper()
	var elems []tftypes.Value
	if err := v.As(&elems); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		out = append(out, asString(t, e))
	}
	return out
}

// hasWarning reports whether diags carries a warning whose summary
// contains s.
func hasWarning(diags []*tfprotov6.Diagnostic, s string) bool {
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityWarning && strings.Contains(d.Summary, s) {
			return true
		}
	}
	return false
}
