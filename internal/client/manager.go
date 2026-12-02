package client

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ManagerConfig is the RUCKUS SmartZone / switch registrar agent's
// configuration ("manager ..."). The zero value is what the running
// config means with no manager lines: the agent enabled, registrar
// discovery off, no port list (the CLI help says the default port is
// 443).
type ManagerConfig struct {
	// Disabled is "manager disable".
	Disabled bool
	// Registrar is "manager registrar [HOST]": discovery through the
	// switch registrar.
	Registrar bool
	// RegistrarHost is the registrar's host, "" for the default
	// (sw-registrar.ruckuswireless.com on icx00), which prints bare.
	RegistrarHost string
	// PortList is "manager port-list P...", nil for none.
	PortList []int
}

const (
	managerDisable   = "manager disable"
	managerRegistrar = "manager registrar"
	managerPortList  = "manager port-list"
)

// ParseRunningConfigManager reads the manager lines of a "show
// running-config" output. Other manager lines (active-list,
// backup-list, ...) are not read.
func ParseRunningConfigManager(output string) (ManagerConfig, error) {
	var c ManagerConfig
	for _, line := range rootLines(output) {
		if !strings.HasPrefix(line, "manager ") {
			continue
		}
		switch {
		case line == managerDisable:
			c.Disabled = true
		case line == managerRegistrar:
			c.Registrar = true
		case strings.HasPrefix(line, managerRegistrar+" "):
			c.Registrar = true
			c.RegistrarHost = strings.TrimPrefix(line, managerRegistrar+" ")
		case strings.HasPrefix(line, managerPortList+" "):
			for _, f := range strings.Fields(strings.TrimPrefix(line, managerPortList+" ")) {
				p, err := strconv.Atoi(f)
				if err != nil || p < 1 || p > 65535 {
					return ManagerConfig{}, halfRead(line)
				}
				c.PortList = append(c.PortList, p)
			}
		case strings.HasPrefix(managerDisable, line), strings.HasPrefix(managerRegistrar, line), strings.HasPrefix(managerPortList, line):
			// A line cut inside one of the keywords.
			return ManagerConfig{}, halfRead(line)
		}
	}
	return c, nil
}

func joinPorts(ports []int) string {
	s := make([]string, len(ports))
	for i, p := range ports {
		s[i] = strconv.Itoa(p)
	}
	return strings.Join(s, " ")
}

// BuildManagerConfig returns the configuration that turns current into
// desired, or "" when they agree. The switch changes the port list only
// while the agent is disabled ("SZ is not in disabled state so unable
// to configure"), so a port list change is wrapped in "manager disable"
// and, unless desired stays disabled, "no manager disable". A host goes
// back to the default through "no manager registrar".
func BuildManagerConfig(current, desired ManagerConfig) string {
	var lines []string
	portsChange := !slices.Equal(current.PortList, desired.PortList)
	if !current.Disabled && (desired.Disabled || portsChange) {
		lines = append(lines, managerDisable)
	}
	switch {
	case current.Registrar == desired.Registrar && current.RegistrarHost == desired.RegistrarHost:
	case !desired.Registrar:
		lines = append(lines, "no "+managerRegistrar)
	case desired.RegistrarHost != "":
		lines = append(lines, managerRegistrar+" "+desired.RegistrarHost)
	default:
		if current.Registrar {
			lines = append(lines, "no "+managerRegistrar)
		}
		lines = append(lines, managerRegistrar)
	}
	if portsChange {
		if len(current.PortList) > 0 {
			lines = append(lines, "no "+managerPortList+" "+joinPorts(current.PortList))
		}
		if len(desired.PortList) > 0 {
			lines = append(lines, managerPortList+" "+joinPorts(desired.PortList))
		}
	}
	if !desired.Disabled && (current.Disabled || portsChange) {
		lines = append(lines, "no "+managerDisable)
	}
	return strings.Join(lines, "\n")
}

// String describes c without the noise of a struct dump.
func (c ManagerConfig) String() string {
	return fmt.Sprintf("disabled=%t registrar=%t host=%q ports=%v", c.Disabled, c.Registrar, c.RegistrarHost, c.PortList)
}
