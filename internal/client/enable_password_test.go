package client

import "testing"

// Vectors from `openssl passwd -1 -salt SALT PASSWORD`.
func TestMD5Crypt(t *testing.T) {
	for _, v := range []struct{ pw, salt, want string }{
		{"abc", "s4ltS4lt", "$1$s4ltS4lt$ZbkzDgwDrWl1PL52AnuNZ1"},
		{"password", "s4ltS4lt", "$1$s4ltS4lt$FywGmxWb/jmH0wUK4y28.1"},
		{"", "ab", "$1$ab$rn6aQS/o7141mj179E/zA."},
	} {
		if got := MD5Crypt(v.pw, v.salt); got != v.want {
			t.Errorf("MD5Crypt(%q, %q) = %q, want %q", v.pw, v.salt, got, v.want)
		}
		if !MD5CryptMatches(v.pw, v.want) || MD5CryptMatches(v.pw+"x", v.want) {
			t.Errorf("MD5CryptMatches wrong for %q", v.pw)
		}
	}
	if MD5CryptMatches("abc", "not a hash") {
		t.Error("matched a non-hash")
	}
}

func TestParseRunningConfigEnablePassword(t *testing.T) {
	for cfg, want := range map[string]bool{
		"enable aaa console\r\nenable super-user-password .....\r\nend\r\n": true,
		"enable aaa console\r\nhostname icx00\r\nend\r\n":                   false,
	} {
		if got, err := ParseRunningConfigEnablePassword(cfg); err != nil || got != want {
			t.Errorf("%q: got %v, %v", cfg, got, err)
		}
	}
	if got, err := ParseRunningConfigEnablePassword(fixtureConfig(t)); err != nil || got {
		t.Errorf("icx00: got %v, %v", got, err)
	}
}
