package client

import (
	"fmt"
	"strings"
)

// halfRead is the error a running-config parser returns for a line it
// recognizes but cannot finish reading. Skipping such a line would read
// the setting as absent: a hostname cut short by wrapping would look
// like no hostname. Add a case to halfread_test.go for each parser.
func halfRead(line string) error {
	return fmt.Errorf("fastiron: cannot parse running-config line %q", line)
}

// configLines returns the lines of a "show running-config" output with
// carriage returns and trailing spaces removed, leading indentation
// kept. It drops what carries no configuration: the "Current
// configuration:" banner, blank lines and the "!" separators FastIron
// prints between blocks (many in a row), and stops at the "end" that
// closes the config. Output cut off before "end" is still parsed; a
// caller that needs the whole config checks it with ConfigComplete.
func configLines(output string) []string {
	var out []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r \t")
		switch {
		case line == "", line == "!", line == "Current configuration:":
			continue
		case line == "end":
			return out
		}
		out = append(out, line)
	}
	return out
}

// ConfigComplete reports whether a running-config output ends with the
// "end" line, that is, was read to the end.
func ConfigComplete(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimRight(line, "\r \t") == "end" {
			return true
		}
	}
	return false
}

// rootLines returns the root-level (unindented) lines of a
// running-config output, as configLines cleans them.
func rootLines(output string) []string {
	var out []string
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			out = append(out, line)
		}
	}
	return out
}

// ParseRunningConfigHostname returns the hostname set in a "show
// running-config" output. It is "" when there is no hostname statement,
// which is the firmware default ("no hostname" removes the statement).
func ParseRunningConfigHostname(output string) (string, error) {
	name := ""
	for _, line := range rootLines(output) {
		switch {
		case line == "hostname":
			return "", halfRead(line)
		case strings.HasPrefix(line, "hostname "):
			name = strings.TrimSpace(strings.TrimPrefix(line, "hostname "))
		}
	}
	return name, nil
}

// BuildHostnameConfig returns the configuration that makes the hostname
// name; "" removes it, reverting to the firmware default.
func BuildHostnameConfig(name string) string {
	if name == "" {
		return "no hostname"
	}
	return "hostname " + name
}
