package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// testEnableHash is `openssl passwd -1 -salt s4ltS4lt abc`.
const testEnableHash = "$1$s4ltS4lt$ZbkzDgwDrWl1PL52AnuNZ1"

func enablePasswordSet(t *testing.T, f *fakeSwitch) bool {
	t.Helper()
	ok, err := client.ParseRunningConfigEnablePassword(f.shows["show running-config"])
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestEnablePasswordLifecycle(t *testing.T) {
	f := fixtureSwitch(t)
	emulate(f)
	ts := newTestServerWith(t, f, map[string]tftypes.Value{"enable_password": tfString("abc")})
	ot := ts.resourceType("fastiron_enable_password")
	ts.planApply("fastiron_enable_password", ts.null(ot), ts.object(ot, map[string]tftypes.Value{"id": nullID, "password_hash": tfString(testEnableHash)}))
	if want := "enable super-user-password 8 " + testEnableHash; strings.Join(f.config, "|") != want {
		t.Fatalf("sent %q, want %q", f.config, want)
	}
	state := map[string]tftypes.Value{"id": tfString("super_user"), "password_hash": tfString(testEnableHash)}
	if got := ts.read("fastiron_enable_password", state); got == nil || !got["password_hash"].Equal(tfString(testEnableHash)) {
		t.Fatalf("read %v", got)
	}

	f.config = nil
	resp := ts.apply("fastiron_enable_password", ts.object(ot, state), ts.null(ot))
	failOnDiags(t, "delete", resp.Diagnostics)
	if strings.Join(f.config, "|") != "no enable super-user-password" || enablePasswordSet(t, f) {
		t.Fatalf("sent %q, set %v", f.config, enablePasswordSet(t, f))
	}
	if got := ts.read("fastiron_enable_password", state); got != nil {
		t.Fatalf("read %v with no password set", got)
	}
}

// The provider refuses a hash its own enable password does not match,
// and never quotes the hash.
func TestEnablePasswordLockoutGuard(t *testing.T) {
	for name, extra := range map[string]map[string]tftypes.Value{
		"unset": nil,
		"other": {"enable_password": tfString("abd")},
	} {
		f := fixtureSwitch(t)
		emulate(f)
		ts := newTestServerWith(t, f, extra)
		ot := ts.resourceType("fastiron_enable_password")
		resp := ts.apply("fastiron_enable_password", ts.null(ot), ts.object(ot, map[string]tftypes.Value{"id": nullID, "password_hash": tfString(testEnableHash)}))
		if len(resp.Diagnostics) == 0 || !strings.Contains(resp.Diagnostics[0].Detail, "lock itself out") || len(f.config) != 0 {
			t.Errorf("%s: diagnostics %v, sent %q", name, resp.Diagnostics, f.config)
		}
		for _, d := range resp.Diagnostics {
			if strings.Contains(d.Summary+d.Detail, testEnableHash) {
				t.Errorf("%s: diagnostic quotes the hash", name)
			}
		}
	}
}

func TestEnablePasswordRedacted(t *testing.T) {
	if got := redactConfig(client.BuildEnablePasswordConfig(testEnableHash)); strings.Contains(got, testEnableHash) {
		t.Fatalf("redacted to %q", got)
	}
}
