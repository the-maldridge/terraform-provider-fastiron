package client

import "strings"

// ManagementServices are the management servers the provider switches
// on and off. Only the state that differs from the firmware default
// prints, as recorded on icx00 (08.0.95rT211): telnet and HTTP default
// on ("no telnet server", "no web-management http"), HTTPS off
// ("web-management https").
type ManagementServices struct {
	Telnet bool
	HTTP   bool
	HTTPS  bool
}

// DefaultManagementServices is the firmware default.
var DefaultManagementServices = ManagementServices{Telnet: true, HTTP: true}

var managementServiceLines = []struct {
	on, off string
	field   func(*ManagementServices) *bool
}{
	{"telnet server", "no telnet server", func(m *ManagementServices) *bool { return &m.Telnet }},
	{"web-management http", "no web-management http", func(m *ManagementServices) *bool { return &m.HTTP }},
	{"web-management https", "no web-management https", func(m *ManagementServices) *bool { return &m.HTTPS }},
}

// ParseRunningConfigManagementServices reads the services' state from
// a "show running-config" output, starting from the defaults.
func ParseRunningConfigManagementServices(output string) (ManagementServices, error) {
	m := DefaultManagementServices
	for _, line := range rootLines(output) {
		for _, l := range managementServiceLines {
			switch line {
			case l.on:
				*l.field(&m) = true
			case l.off:
				*l.field(&m) = false
			}
		}
	}
	return m, nil
}

// BuildManagementServicesConfig returns the configuration that turns
// current into desired, or "" when they agree.
func BuildManagementServicesConfig(current, desired ManagementServices) string {
	var lines []string
	for _, l := range managementServiceLines {
		cur, want := *l.field(&current), *l.field(&desired)
		switch {
		case cur == want:
		case want:
			lines = append(lines, l.on)
		default:
			lines = append(lines, l.off)
		}
	}
	return strings.Join(lines, "\n")
}
