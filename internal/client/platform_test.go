package client

import (
	"regexp"
	"strings"
	"testing"
)

// fullMatch reports whether re matches all of line, as a prompt matcher
// tests the last line of the buffer.
func fullMatch(re *regexp.Regexp, line string) bool {
	m := re.FindStringIndex(line)
	return m != nil && m[0] == 0 && m[1] == len(line)
}

func TestPrompts(t *testing.T) {
	tests := []struct {
		line string
		re   *regexp.Regexp
		want bool
	}{
		{"SSH@icx00>", userPrompt, true},
		{"icx00>", userPrompt, true},
		{"ICX7150-C12-POE Router>", userPrompt, true},
		{"SSH@icx00#", privilegedPrompt, true},
		{"icx00#", privilegedPrompt, true},
		{"icx00(config)#", configPrompt, true},
		{"SSH@icx00(config-vlan-10)#", configPrompt, true},
		{"icx00(config-if-e1000-1/1/1)#", configPrompt, true},
		{"icx00(config)#", privilegedPrompt, false},
		// The first piece of a rejection, as the console delivers it.
		{"Invalid input ->", userPrompt, false},
		{"Invalid input ->", privilegedPrompt, false},
		{"Please Enter Login Name:", userPrompt, false},
	}
	for _, tc := range tests {
		if got := fullMatch(tc.re, tc.line); got != tc.want {
			t.Errorf("%q against %s = %v, want %v", tc.line, tc.re, got, tc.want)
		}
	}
}

// TestManagementVLANRefusalFails checks the switch's refusal of a second
// management VLAN, as recorded on icx00's console, counts as a failure.
func TestManagementVLANRefusalFails(t *testing.T) {
	out := "management-vlan\r\nERROR: MANAGEMENT VLAN has been configured as 10\r\n"
	for _, f := range failures {
		if strings.Contains(out, f) {
			return
		}
	}
	t.Fatalf("no failure string matches %q", out)
}
