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
// TestRefusalsFail checks that refusals recorded on icx00 match a
// failure string.
func TestRefusalsFail(t *testing.T) {
	for _, out := range []string{
		"management-vlan\r\nERROR: MANAGEMENT VLAN has been configured as 10\r\n",
		"no manager port-list 987\r\nSZ is not in disabled state so unable to configure\r\n",
	} {
		matched := false
		for _, f := range failures {
			matched = matched || strings.Contains(out, f)
		}
		if !matched {
			t.Errorf("no failure string matches %q", out)
		}
	}
	// Messages icx00 prints on success must not match.
	for _, out := range []string{
		"no manager registrar\r\nSwitch registrar discovery feature is disabled.\r\n",
		"manager registrar r.example.net\r\nSZ switch registrar is set to r.example.net\r\n",
		"manager disable\r\nSZ Disable Initiated...\r\nSZ Connection would be disconnected now if connected...\r\n",
		"no web-management https\r\nNote: ip ssl client continues to be in enabled mode if enabled\r\n",
	} {
		for _, f := range failures {
			if strings.Contains(out, f) {
				t.Errorf("failure string %q matches a success: %q", f, out)
			}
		}
	}
}
