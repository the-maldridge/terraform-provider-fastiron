package client

import (
	"os"
	"strings"
	"testing"
)

func fixtureConfig(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(fixtureDir + "running_config.cfg")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseRunningConfigHostname(t *testing.T) {
	rc := fixtureConfig(t)
	tests := map[string]struct {
		cfg  string
		want string
	}{
		"fixture":      {rc, "icx00"},
		"crlf":         {strings.ReplaceAll(rc, "\n", "\r\n"), "icx00"},
		"absent":       {"!\nvlan 1 name DEFAULT-VLAN by port\n!\nend\n", ""},
		"trailing":     {"hostname sw1  \nend\n", "sw1"},
		"after end":    {"end\nhostname ignored\n", ""},
		"not in block": {"interface ethernet 1/1/1\n hostname nope\n!\nend\n", ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParseRunningConfigHostname(tc.cfg)
			if err != nil || got != tc.want {
				t.Fatalf("ParseRunningConfigHostname = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestParseRunningConfigHostnameHalfRead(t *testing.T) {
	_, err := ParseRunningConfigHostname("hostname\nend\n")
	if err == nil || !strings.Contains(err.Error(), `"hostname"`) {
		t.Fatalf("err = %v, want an error quoting the line", err)
	}
}

func TestBuildHostnameConfig(t *testing.T) {
	if got := BuildHostnameConfig("sw1"); got != "hostname sw1" {
		t.Errorf("BuildHostnameConfig(sw1) = %q", got)
	}
	if got := BuildHostnameConfig(""); got != "no hostname" {
		t.Errorf("BuildHostnameConfig(\"\") = %q", got)
	}
}

func TestConfigComplete(t *testing.T) {
	if !ConfigComplete(fixtureConfig(t)) {
		t.Error("fixture config is complete")
	}
	if ConfigComplete("hostname x\r\n") {
		t.Error("output without end is not complete")
	}
}

func TestConfigLinesDropsNoise(t *testing.T) {
	got := configLines(fixtureConfig(t))
	for _, l := range got {
		if l == "!" || l == "" || strings.HasSuffix(l, " ") || strings.Contains(l, "\r") {
			t.Fatalf("configLines kept noise line %q", l)
		}
	}
	if got[0] != "ver 08.0.95rT211" {
		t.Errorf("first line = %q", got[0])
	}
}
