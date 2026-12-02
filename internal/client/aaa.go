package client

import (
	"fmt"
	"slices"
	"strings"
)

// AAAMethods are the authentication methods of an "aaa authentication
// ... default" list, as icx00 lists them ("aaa authentication login
// default ?"). A list names each method at most once, in the order they
// are tried.
var AAAMethods = []string{"enable", "line", "local", "none", "radius", "tacacs", "tacacs+"}

// AAAConfig is the part of the AAA configuration the provider manages.
// The zero value is the firmware default: no lines.
type AAAConfig struct {
	// Login is "aaa authentication login default <methods>", nil when
	// there is no such line.
	Login []string
	// WebServer is "aaa authentication web-server default <methods>".
	WebServer []string
	// LoginPrivilegeMode is "aaa authentication login privilege-mode":
	// a login lands in privileged exec.
	LoginPrivilegeMode bool
	// EnableConsole is "enable aaa console": the console logs in
	// through AAA too.
	EnableConsole bool
}

const (
	aaaLogin         = "aaa authentication login default"
	aaaWebServer     = "aaa authentication web-server default"
	aaaPrivilegeMode = "aaa authentication login privilege-mode"
	aaaConsole       = "enable aaa console"
)

// ParseRunningConfigAAA reads the managed AAA lines of a "show
// running-config" output. Other "aaa" lines (accounting, authorization,
// the enable, snmp-server and dot1x lists) are not read.
func ParseRunningConfigAAA(output string) (AAAConfig, error) {
	var c AAAConfig
	for _, line := range rootLines(output) {
		switch {
		case line == aaaPrivilegeMode:
			c.LoginPrivilegeMode = true
		case line == aaaConsole:
			c.EnableConsole = true
		case strings.HasPrefix(line, aaaLogin):
			m, err := parseAAAMethods(line, aaaLogin)
			if err != nil {
				return AAAConfig{}, err
			}
			c.Login = m
		case strings.HasPrefix(line, aaaWebServer):
			m, err := parseAAAMethods(line, aaaWebServer)
			if err != nil {
				return AAAConfig{}, err
			}
			c.WebServer = m
		}
	}
	return c, nil
}

func parseAAAMethods(line, prefix string) ([]string, error) {
	rest := strings.TrimPrefix(line, prefix)
	if rest != "" && rest[0] != ' ' {
		return nil, halfRead(line)
	}
	m := strings.Fields(rest)
	if len(m) == 0 {
		return nil, halfRead(line)
	}
	for _, x := range m {
		if !slices.Contains(AAAMethods, x) {
			return nil, halfRead(line)
		}
	}
	return m, nil
}

// BuildAAAConfig returns the configuration that turns current into
// desired, or "" when they agree. A changed list is written over the old
// one rather than removed first, so login never goes without a list in
// between; a list that goes is removed with "no" and its current
// methods.
func BuildAAAConfig(current, desired AAAConfig) string {
	var lines []string
	list := func(prefix string, cur, want []string) {
		switch {
		case slices.Equal(cur, want):
		case len(want) == 0:
			lines = append(lines, fmt.Sprintf("no %s %s", prefix, strings.Join(cur, " ")))
		default:
			lines = append(lines, prefix+" "+strings.Join(want, " "))
		}
	}
	flag := func(line string, cur, want bool) {
		switch {
		case cur == want:
		case want:
			lines = append(lines, line)
		default:
			lines = append(lines, "no "+line)
		}
	}
	list(aaaLogin, current.Login, desired.Login)
	list(aaaWebServer, current.WebServer, desired.WebServer)
	flag(aaaPrivilegeMode, current.LoginPrivilegeMode, desired.LoginPrivilegeMode)
	flag(aaaConsole, current.EnableConsole, desired.EnableConsole)
	return strings.Join(lines, "\n")
}
