package provider

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func TestValidateVLANName(t *testing.T) {
	for name, tc := range map[string]struct {
		in      string
		wantErr bool
	}{
		"plain":      {"LAN", false},
		"dash":       {"DEFAULT-VLAN", false},
		"32 chars":   {strings.Repeat("a", 32), false},
		"33 chars":   {strings.Repeat("a", 33), true},
		"empty":      {"", true},
		"with space": {"My LAN", true},
		"tab":        {"a\tb", true},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateVLANName(tc.in); (err != nil) != tc.wantErr {
				t.Fatalf("validateVLANName(%q) = %v, wantErr %v", tc.in, err, tc.wantErr)
			}
		})
	}
}

// vlanObj builds a fastiron_vlan state or plan.
func vlanObj(ts *testServer, id int64, name string, tagged, untagged []string) *tfprotov6.DynamicValue {
	vals := map[string]tftypes.Value{
		"id":             tfString(strconv.FormatInt(id, 10)),
		"vlan_id":        tfInt(id),
		"tagged_ports":   tfStringSet(tagged...),
		"untagged_ports": tfStringSet(untagged...),
	}
	if name != "" {
		vals["name"] = tfString(name)
	}
	return ts.object(ts.resourceType("fastiron_vlan"), vals)
}

// planNoName is a plan whose name is unknown, as for a VLAN created
// without one.
func planNoName(ts *testServer, id int64, tagged, untagged []string) *tfprotov6.DynamicValue {
	return ts.object(ts.resourceType("fastiron_vlan"), map[string]tftypes.Value{
		"id":             tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"vlan_id":        tfInt(id),
		"name":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"tagged_ports":   tfStringSet(tagged...),
		"untagged_ports": tfStringSet(untagged...),
	})
}

func vlansOf(t *testing.T, f *fakeSwitch) map[int]client.VLANConfig {
	t.Helper()
	v, err := client.ParseRunningConfigVLANs(f.shows["show running-config"])
	if err != nil {
		t.Fatalf("emulated running config does not parse: %v\n%s", err, f.shows["show running-config"])
	}
	return v
}

// TestEmulatorKeepsTheFixture checks the emulator itself: re-rendering
// the VLAN blocks of icx00 without a change must not change what a
// parser sees, and it must refuse what the switch refuses.
func TestEmulatorKeepsTheFixture(t *testing.T) {
	f := fixtureSwitch(t)
	want := vlansOf(t, f)
	emulate(f)
	if err := f.onConfigErr("vlan 10"); err != nil {
		t.Fatal(err)
	}
	if got := vlansOf(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("re-rendered VLANs differ:\n%+v\nwant\n%+v", got, want)
	}
	if !strings.Contains(f.shows["show running-config"], " default-gateway  172.16.34.1 1 dynamic") {
		t.Error("emulator dropped the lines it does not model")
	}
	err := f.onConfigErr("vlan 40 name X by port\nuntagged ethe 1/1/4\nexit")
	if err == nil || !strings.Contains(err.Error(), "are already a member of VLAN 10") {
		t.Fatalf("untagged in a second VLAN = %v, want the already-a-member error", err)
	}
}

func TestVLANRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_vlan", map[string]tftypes.Value{"id": tfString("30")})
	if got == nil {
		t.Fatal("vlan 30 removed from state")
	}
	if asString(t, got["name"]) != "MGMT" ||
		!reflect.DeepEqual(asStrings(t, got["tagged_ports"]), []string{"1/3/1", "1/3/2"}) ||
		len(asStrings(t, got["untagged_ports"])) != 3 {
		t.Fatalf("state = %v", got)
	}
	if got := ts.read("fastiron_vlan", map[string]tftypes.Value{"id": tfString("999")}); got != nil {
		t.Fatalf("absent vlan read as %v, want removed", got)
	}
}

func TestVLANCreateNew(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	resp := ts.apply("fastiron_vlan", nil, planNoName(ts, 20, []string{"1/3/1", "1/3/2"}, []string{"1/2/2"}))
	// 1/2/2 is untagged in VLAN 30 on icx00, so it is taken from there.
	failOnDiags(t, "create", resp.Diagnostics)
	if got := strings.Join(f.config, "|"); got != "vlan 30\nno untagged ethe 1/2/2\nexit\nvlan 20 by port\ntagged ethe 1/3/1 to 1/3/2\nuntagged ethe 1/2/2\nexit" {
		t.Fatalf("sent %q", got)
	}
	v := vlansOf(t, f)
	if !reflect.DeepEqual(v[20].Untagged, []string{"1/2/2"}) || !reflect.DeepEqual(v[30].Untagged, []string{"1/1/12", "1/2/1"}) {
		t.Fatalf("vlans = 20:%+v 30:%+v", v[20], v[30])
	}
	st := ts.attrs(ts.resourceType("fastiron_vlan"), resp.NewState)
	if asString(t, st["id"]) != "20" || asString(t, st["name"]) != "" {
		t.Fatalf("state = %v", st)
	}
}

func TestVLANCreateAdoptsMatchingVLAN(t *testing.T) {
	// icx00 already has VLAN 25 as planned: nothing is sent.
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	resp := ts.apply("fastiron_vlan", nil, vlanObj(ts, 25, "Media", []string{"1/3/1", "1/3/2"}, nil))
	failOnDiags(t, "create", resp.Diagnostics)
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestVLANMoveIsOrderIndependent(t *testing.T) {
	// Ports 1/1/4 and 1/1/5 move from VLAN 10 to a new VLAN 40. Terraform
	// may apply either resource first; the switch refuses untagged in two
	// VLANs, so both orders must end the same.
	newPlan := func(ts *testServer) *tfprotov6.DynamicValue {
		return planNoName(ts, 40, nil, []string{"1/1/4", "1/1/5"})
	}
	shrunk := func(ts *testServer) *tfprotov6.DynamicValue {
		return vlanObj(ts, 10, "LAN",
			[]string{"1/1/1", "1/1/2", "1/1/3", "1/1/12", "1/3/1", "1/3/2"},
			[]string{"1/1/6", "1/1/7", "1/1/8", "1/1/9", "1/1/10", "1/1/11"})
	}
	prior10 := func(ts *testServer) *tfprotov6.DynamicValue {
		return vlanObj(ts, 10, "LAN",
			[]string{"1/1/1", "1/1/2", "1/1/3", "1/1/12", "1/3/1", "1/3/2"},
			[]string{"1/1/4", "1/1/5", "1/1/6", "1/1/7", "1/1/8", "1/1/9", "1/1/10", "1/1/11"})
	}
	check := func(t *testing.T, f *fakeSwitch) {
		v := vlansOf(t, f)
		if !reflect.DeepEqual(v[40].Untagged, []string{"1/1/4", "1/1/5"}) {
			t.Errorf("vlan 40 untagged = %v", v[40].Untagged)
		}
		if !reflect.DeepEqual(v[10].Untagged, []string{"1/1/6", "1/1/7", "1/1/8", "1/1/9", "1/1/10", "1/1/11"}) {
			t.Errorf("vlan 10 untagged = %v", v[10].Untagged)
		}
	}

	t.Run("new vlan first", func(t *testing.T) {
		f := fixtureSwitch(t)
		emulate(f)
		ts := newTestServer(t, f)
		failOnDiags(t, "create 40", ts.apply("fastiron_vlan", nil, newPlan(ts)).Diagnostics)
		before := len(f.config)
		failOnDiags(t, "update 10", ts.apply("fastiron_vlan", prior10(ts), shrunk(ts)).Diagnostics)
		if len(f.config) != before {
			t.Errorf("the second apply sent %q, want nothing: the port had already moved", f.config[before:])
		}
		check(t, f)
	})
	t.Run("old vlan first", func(t *testing.T) {
		f := fixtureSwitch(t)
		emulate(f)
		ts := newTestServer(t, f)
		failOnDiags(t, "update 10", ts.apply("fastiron_vlan", prior10(ts), shrunk(ts)).Diagnostics)
		failOnDiags(t, "create 40", ts.apply("fastiron_vlan", nil, newPlan(ts)).Diagnostics)
		for _, c := range f.config {
			if strings.HasPrefix(c, "vlan 10\nno untagged ethe 1/1/4") && strings.Contains(c, "vlan 40") {
				t.Errorf("the second apply tried to take a port that was already free: %q", c)
			}
		}
		check(t, f)
	})
}

func TestVLANUpdateTaggedUntaggedFlip(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	// 1/1/3 goes from tagged to untagged in VLAN 15.
	prior := vlanObj(ts, 15, "Trusted", []string{"1/1/1", "1/1/2", "1/1/3", "1/1/12", "1/3/1", "1/3/2"}, nil)
	plan := vlanObj(ts, 15, "Trusted", []string{"1/1/1", "1/1/2", "1/1/12", "1/3/1", "1/3/2"}, []string{"1/1/3"})
	// 1/1/3 is tagged in VLAN 10 and untagged nowhere: allowed.
	failOnDiags(t, "update", ts.apply("fastiron_vlan", prior, plan).Diagnostics)
	if got := f.config[len(f.config)-1]; got != "vlan 15\nno tagged ethe 1/1/3\nuntagged ethe 1/1/3\nexit" {
		t.Fatalf("sent %q", got)
	}
}

func TestVLANRename(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	prior := vlanObj(ts, 25, "Media", []string{"1/3/1", "1/3/2"}, nil)
	failOnDiags(t, "update", ts.apply("fastiron_vlan", prior, vlanObj(ts, 25, "AV", []string{"1/3/1", "1/3/2"}, nil)).Diagnostics)
	if got := strings.Join(f.config, "|"); got != "vlan 25 name AV\nexit" {
		t.Fatalf("sent %q", got)
	}
	if vlansOf(t, f)[25].Name != "AV" {
		t.Fatal("name not changed")
	}
}

func TestVLANDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	prior := vlanObj(ts, 25, "Media", []string{"1/3/1", "1/3/2"}, nil)
	resp := ts.apply("fastiron_vlan", prior, ts.null(ts.resourceType("fastiron_vlan")))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := strings.Join(f.config, "|"); got != "no vlan 25" {
		t.Fatalf("sent %q, want no vlan 25 and no confirmation", got)
	}
	if _, still := vlansOf(t, f)[25]; still {
		t.Fatal("vlan 25 still present")
	}
	// A second delete finds it gone and sends nothing.
	n := len(f.config)
	failOnDiags(t, "delete again", ts.apply("fastiron_vlan", prior, ts.null(ts.resourceType("fastiron_vlan"))).Diagnostics)
	if len(f.config) != n {
		t.Fatalf("sent %q for a VLAN that was gone", f.config[n:])
	}
}

func TestVLANDeleteDefaultVLAN(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	prior := vlanObj(ts, 1, "DEFAULT-VLAN", nil, nil)
	resp := ts.apply("fastiron_vlan", prior, ts.null(ts.resourceType("fastiron_vlan")))
	failOnDiags(t, "delete", resp.Diagnostics)
	if !hasWarning(resp.Diagnostics, "Default VLAN not deleted") || len(f.config) != 0 {
		t.Fatalf("diagnostics = %v, sent %q; want a warning and nothing sent", resp.Diagnostics, f.config)
	}
}

func TestVLANNotAppliedIsAnError(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "tagged ethe 1/3/1 to 1/3/2")
	ts := newTestServer(t, f)
	resp := ts.apply("fastiron_vlan", nil, planNoName(ts, 20, []string{"1/3/1", "1/3/2"}, nil))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "tagged ports missing: 1/3/1, 1/3/2") {
		t.Fatalf("diagnostics = %v, want the missing ports named", resp.Diagnostics)
	}
}

func validateVLANConfig(t *testing.T, ts *testServer, vals map[string]tftypes.Value) []*tfprotov6.Diagnostic {
	t.Helper()
	ot := ts.resourceType("fastiron_vlan")
	resp, err := ts.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: "fastiron_vlan",
		Config:   ts.object(ot, vals),
	})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Diagnostics
}

func TestVLANValidateConfig(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	tests := map[string]struct {
		vals    map[string]tftypes.Value
		wantErr string
	}{
		"fine":                  {map[string]tftypes.Value{"vlan_id": tfInt(10), "tagged_ports": tfStringSet("1/1/1"), "untagged_ports": tfStringSet("1/1/2")}, ""},
		"both":                  {map[string]tftypes.Value{"vlan_id": tfInt(10), "tagged_ports": tfStringSet("1/1/1"), "untagged_ports": tfStringSet("1/1/1")}, "cannot be tagged and untagged"},
		"default vlan untagged": {map[string]tftypes.Value{"vlan_id": tfInt(1), "untagged_ports": tfStringSet("1/1/1")}, "implicit"},
		"default vlan tagged":   {map[string]tftypes.Value{"vlan_id": tfInt(1), "tagged_ports": tfStringSet("1/1/1")}, ""},
		"id too big":            {map[string]tftypes.Value{"vlan_id": tfInt(4096)}, "4095"},
		"bad port":              {map[string]tftypes.Value{"vlan_id": tfInt(10), "tagged_ports": tfStringSet("24")}, "unit/slot/port"},
		"duplicate spelling":    {map[string]tftypes.Value{"vlan_id": tfInt(10), "tagged_ports": tfStringSet("1/1/1", "01/1/1")}, "twice"},
		"bad name":              {map[string]tftypes.Value{"vlan_id": tfInt(10), "name": tfString("a b")}, "without whitespace"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var errs []string
			for _, d := range validateVLANConfig(t, ts, tc.vals) {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					errs = append(errs, d.Summary+": "+d.Detail)
				}
			}
			all := strings.Join(errs, "\n")
			if tc.wantErr == "" && all != "" {
				t.Fatalf("unexpected errors: %s", all)
			}
			if tc.wantErr != "" && !strings.Contains(all, tc.wantErr) {
				t.Fatalf("errors = %q, want one containing %q", all, tc.wantErr)
			}
		})
	}
}

func TestVLANSwitchRefusalReachesTerraform(t *testing.T) {
	f := fixtureSwitch(t)
	f.onConfigErr = func(string) error {
		return fmt.Errorf("Port(s) ethe 1/1/4  are already a member of VLAN 999")
	}
	ts := newTestServer(t, f)
	resp := ts.apply("fastiron_vlan", nil, planNoName(ts, 40, nil, []string{"1/1/4"}))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "already a member of VLAN 999") {
		t.Fatalf("diagnostics = %v, want the switch's message", resp.Diagnostics)
	}
	if resp.NewState != nil {
		if st := ts.attrs(ts.resourceType("fastiron_vlan"), resp.NewState); st != nil {
			t.Fatalf("state = %v after a refused create", st)
		}
	}
}
