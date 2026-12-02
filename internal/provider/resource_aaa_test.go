package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

func tfStringList(vals ...string) tftypes.Value {
	if vals == nil {
		return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil)
	}
	elems := make([]tftypes.Value, len(vals))
	for i, v := range vals {
		elems[i] = tfString(v)
	}
	return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, elems)
}

func aaaOf(t *testing.T, f *fakeSwitch) client.AAAConfig {
	t.Helper()
	c, err := client.ParseRunningConfigAAA(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// aaaVals is an fastiron_aaa object; a nil list is unset, a nil bool is
// unset.
func aaaVals(id tftypes.Value, login, web []string, priv, console *bool) map[string]tftypes.Value {
	v := map[string]tftypes.Value{
		"id": id, "login": tfStringList(login...), "web_server": tfStringList(web...),
		"login_privilege_mode": tftypes.NewValue(tftypes.Bool, nil),
		"enable_console":       tftypes.NewValue(tftypes.Bool, nil),
	}
	if priv != nil {
		v["login_privilege_mode"] = tfBool(*priv)
	}
	if console != nil {
		v["enable_console"] = tfBool(*console)
	}
	return v
}

var (
	yes, no = true, false
	nullID  = tftypes.NewValue(tftypes.String, nil)
)

func TestAAAResourceRead(t *testing.T) {
	ts := newTestServer(t, fixtureSwitch(t))
	got := ts.read("fastiron_aaa", aaaVals(tfString(aaaID), nil, nil, &no, &no))
	if !got["login"].Equal(tfStringList("local")) || !got["web_server"].Equal(tfStringList("local")) ||
		!asBool(t, got["enable_console"]) || asBool(t, got["login_privilege_mode"]) {
		t.Fatalf("state = %v", got)
	}
}

func TestAAAResourceAdoptUnchanged(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_aaa")
	ts.planApply("fastiron_aaa", ts.null(ot), ts.object(ot, aaaVals(nullID, []string{"local"}, []string{"local"}, nil, &yes)))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestAAAResourceUpdate(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_aaa")
	prior := ts.object(ot, aaaVals(tfString(aaaID), []string{"local"}, []string{"local"}, &no, &yes))
	// Login falls back from RADIUS to local; no web list; privilege mode on.
	ts.planApply("fastiron_aaa", prior, ts.object(ot, aaaVals(nullID, []string{"radius", "local"}, nil, &yes, &yes)))
	want := "aaa authentication login default radius local\nno aaa authentication web-server default local\naaa authentication login privilege-mode"
	if strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	if got := aaaOf(t, f); !reflect.DeepEqual(got, client.AAAConfig{Login: []string{"radius", "local"}, LoginPrivilegeMode: true, EnableConsole: true}) {
		t.Fatalf("switch has %+v", got)
	}
}

func TestAAAResourceDelete(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_aaa")
	resp := ts.apply("fastiron_aaa", ts.object(ot, aaaVals(tfString(aaaID), []string{"local"}, []string{"local"}, &no, &yes)), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if got := aaaOf(t, f); !reflect.DeepEqual(got, client.AAAConfig{}) {
		t.Fatalf("switch has %+v after delete", got)
	}
}

func TestAAAResourceNotApplied(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f, "no enable aaa console")
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_aaa")
	prior := ts.object(ot, aaaVals(tfString(aaaID), []string{"local"}, []string{"local"}, &no, &yes))
	resp := ts.apply("fastiron_aaa", prior, ts.object(ot, aaaVals(tfString(aaaID), []string{"local"}, []string{"local"}, &no, &no)))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("update succeeded though the console kept AAA")
	}
}
