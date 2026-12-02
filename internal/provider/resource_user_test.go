package provider

import (
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

const (
	hashA = "$1$scrubbed$0000000000000000000000"
	hashB = "$1$abcdefgh$0123456789abcdefghijkl"
)

// usersSwitch is fixtureSwitch with icx00's "show users", emulated.
func usersSwitch(t *testing.T, ignore ...string) *fakeSwitch {
	t.Helper()
	f := fixtureSwitch(t)
	b, err := os.ReadFile("../../fixtures/fastiron_icx00/shows/show_users.txt")
	if err != nil {
		t.Fatal(err)
	}
	f.shows["show users"] = string(b)
	emulate(f, ignore...)
	return f
}

func usersOf(t *testing.T, f *fakeSwitch) map[string]client.User {
	t.Helper()
	u, err := client.ParseShowUsers(f.shows["show users"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func userVals(id tftypes.Value, name, hash string, priv *int64) map[string]tftypes.Value {
	v := map[string]tftypes.Value{"id": id, "name": tfString(name), "password_hash": tfString(hash), "privilege": tftypes.NewValue(tftypes.Number, nil)}
	if priv != nil {
		v["privilege"] = tfInt(*priv)
	}
	return v
}

func int64p(i int64) *int64 { return &i }

func TestUserResourceRead(t *testing.T) {
	ts := newTestServer(t, usersSwitch(t))
	got := ts.read("fastiron_user", userVals(tfString("super"), "super", hashB, int64p(5)))
	if asString(t, got["password_hash"]) != hashA || !got["privilege"].Equal(tfInt(0)) {
		t.Fatalf("state = %v", got)
	}
	if got := ts.read("fastiron_user", userVals(tfString("gone"), "gone", hashA, int64p(0))); got != nil {
		t.Fatalf("missing user read as %v, want it removed", got)
	}
}

func TestUserResourceAdoptUnchanged(t *testing.T) {
	f := usersSwitch(t)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_user")
	ts.planApply("fastiron_user", ts.null(ot), ts.object(ot, userVals(nullID, "super", hashA, nil)))
	if len(f.config) != 0 {
		t.Fatalf("sent %q, want nothing", f.config)
	}
}

func TestUserResourceCreateUpdateDelete(t *testing.T) {
	f := usersSwitch(t)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_user")
	ts.planApply("fastiron_user", ts.null(ot), ts.object(ot, userVals(nullID, "ops", hashB, int64p(5))))
	if got := usersOf(t, f)["ops"]; got != (client.User{Name: "ops", PasswordHash: hashB, Privilege: 5}) {
		t.Fatalf("after create: %+v", got)
	}
	if !strings.Contains(f.shows["show running-config"], "username ops privilege 5 password .....") {
		t.Fatal("running config has no masked line for ops")
	}
	ts.planApply("fastiron_user", ts.object(ot, userVals(tfString("ops"), "ops", hashB, int64p(5))), ts.object(ot, userVals(nullID, "ops", hashA, nil)))
	if got := usersOf(t, f)["ops"]; got != (client.User{Name: "ops", PasswordHash: hashA, Privilege: 0}) {
		t.Fatalf("after update: %+v", got)
	}
	want := "username ops privilege 5 password 8 " + hashB + "|username ops privilege 0 password 8 " + hashA
	if strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	resp := ts.apply("fastiron_user", ts.object(ot, userVals(tfString("ops"), "ops", hashA, int64p(0))), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if _, ok := usersOf(t, f)["ops"]; ok || strings.Contains(f.shows["show running-config"], "username ops") {
		t.Fatal("ops is still there after delete")
	}
}

func TestUserResourceKeepsProviderUser(t *testing.T) {
	f := usersSwitch(t)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_user")
	// The test provider logs in as "u".
	resp := ts.apply("fastiron_user", ts.object(ot, userVals(tfString("u"), "u", hashA, int64p(0))), ts.null(ot))
	if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Summary, "own user") {
		t.Fatalf("diagnostics = %v, want a refusal", resp.Diagnostics)
	}
	if len(f.config) != 0 {
		t.Fatalf("sent %q", f.config)
	}
}

func TestUserResourceNotApplied(t *testing.T) {
	f := usersSwitch(t, "username super privilege 0 password 8 "+hashB)
	ts := newTestServer(t, f)
	ot := ts.resourceType("fastiron_user")
	resp := ts.apply("fastiron_user", ts.object(ot, userVals(tfString("super"), "super", hashA, int64p(0))), ts.object(ot, userVals(tfString("super"), "super", hashB, int64p(0))))
	if len(resp.Diagnostics) == 0 {
		t.Fatal("update succeeded though the hash did not change")
	}
	if strings.Contains(resp.Diagnostics[0].Detail, hashB) || strings.Contains(resp.Diagnostics[0].Detail, hashA) {
		t.Fatalf("diagnostic quotes a hash: %s", resp.Diagnostics[0].Detail)
	}
}
