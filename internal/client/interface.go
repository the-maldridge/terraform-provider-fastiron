package client

import (
	"fmt"
	"strings"
)

// InterfaceConfig is the part of an `interface ethernet <port>` block of
// the running config that the provider manages. The zero value, but for
// Port, is the port's default: FastIron prints only lines that differ
// from it, and no block at all for a port at its defaults.
type InterfaceConfig struct {
	// Port is the canonical port reference, such as "1/3/1".
	Port string
	// Name is the port name ("port-name ..."), "" for none.
	Name string
	// Disabled is set by a "disable" line.
	Disabled bool
	// DHCPSnoopingTrust is set by a "dhcp snooping trust" line.
	DHCPSnoopingTrust bool
	// Speed is the forced speed and duplex ("speed-duplex 1000-full"),
	// "" for the port's default: autonegotiation on copper ports,
	// "optic-based" on SFP+ ports. Neither default prints a line.
	Speed string
	// STPRootProtect ("spanning-tree root-protect"), STPBPDUGuard
	// ("stp-bpdu-guard") and STPAdminEdgePort ("spanning-tree 802-1w
	// admin-edge-port") are the port's spanning-tree protections, as
	// recorded on icx00.
	STPRootProtect   bool
	STPBPDUGuard     bool
	STPAdminEdgePort bool
}

// Speeds are the forced values of "speed-duplex", as icx00 lists them
// ("speed-duplex ?") on both its 1G and 10G ports. The firmware lists
// the same values everywhere, so a port may refuse one. "auto" and
// "optic", the defaults, are left out: see InterfaceConfig.Speed.
var Speeds = []string{
	"10-full", "10-half", "100-full", "100-half",
	"1000-full", "1000-full-master", "1000-full-slave",
	"2500-full", "2500-full-master", "2500-full-slave",
	"5g-full", "5g-full-master", "5g-full-slave",
	"10g-full", "10g-full-master", "10g-full-slave",
	"40g-full", "100g-full",
}

const (
	ifRootProtect = "spanning-tree root-protect"
	ifBPDUGuard   = "stp-bpdu-guard"
	ifAdminEdge   = "spanning-tree 802-1w admin-edge-port"
)

// ParseRunningConfigInterfaces parses the `interface ethernet <port>`
// blocks of a "show running-config" output, keyed by canonical port. A
// port with no block is at its defaults and is not in the map. Blocks of
// other interfaces (management, ve, lag) and lines the provider does
// not manage are skipped; a managed line that cannot be read is an
// error, because skipping it would reset the setting.
func ParseRunningConfigInterfaces(output string) (map[string]InterfaceConfig, error) {
	ifaces := make(map[string]InterfaceConfig)
	var cur *InterfaceConfig
	flush := func() {
		if cur != nil {
			ifaces[cur.Port] = *cur
			cur = nil
		}
	}
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			flush()
			rest, ok := strings.CutPrefix(line, "interface ethernet")
			if !ok {
				continue
			}
			rest = strings.TrimSpace(rest)
			if strings.Contains(rest, " to ") {
				return nil, fmt.Errorf("fastiron: %q: interface ranges are not supported", line)
			}
			port, err := ParsePortRef(rest)
			if err != nil {
				return nil, halfRead(line)
			}
			cur = &InterfaceConfig{Port: port}
			continue
		}
		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "disable":
			cur.Disabled = true
		case trimmed == "dhcp snooping trust":
			cur.DHCPSnoopingTrust = true
		case strings.HasPrefix(trimmed, "dhcp snooping"):
			return nil, halfRead(line)
		case strings.HasPrefix(trimmed, "port-name "):
			cur.Name = strings.TrimPrefix(trimmed, "port-name ")
		case strings.HasPrefix(trimmed, "port-name"):
			return nil, halfRead(line)
		case strings.HasPrefix(trimmed, "speed-duplex "):
			cur.Speed = strings.TrimPrefix(trimmed, "speed-duplex ")
		case strings.HasPrefix(trimmed, "speed-duplex"):
			return nil, halfRead(line)
		case trimmed == ifRootProtect:
			cur.STPRootProtect = true
		case trimmed == ifBPDUGuard:
			cur.STPBPDUGuard = true
		case trimmed == ifAdminEdge:
			cur.STPAdminEdgePort = true
		case strings.HasPrefix(ifRootProtect, trimmed), strings.HasPrefix(ifBPDUGuard, trimmed), strings.HasPrefix(ifAdminEdge, trimmed):
			// Cut inside one of the protections.
			return nil, halfRead(line)
		}
	}
	flush()
	return ifaces, nil
}

// BuildInterfaceConfig returns the configuration that turns the port's
// current settings into desired, or "" when they are the same. current
// is the port's entry from ParseRunningConfigInterfaces, or its zero
// value with the Port set when the port has no block.
func BuildInterfaceConfig(current, desired InterfaceConfig) string {
	var lines []string
	if desired.Name != current.Name {
		if desired.Name == "" {
			lines = append(lines, "no port-name")
		} else {
			lines = append(lines, "port-name "+desired.Name)
		}
	}
	if desired.Disabled != current.Disabled {
		if desired.Disabled {
			lines = append(lines, "disable")
		} else {
			lines = append(lines, "enable")
		}
	}
	if desired.Speed != current.Speed {
		if desired.Speed == "" {
			lines = append(lines, "no speed-duplex "+current.Speed)
		} else {
			lines = append(lines, "speed-duplex "+desired.Speed)
		}
	}
	if desired.DHCPSnoopingTrust != current.DHCPSnoopingTrust {
		if desired.DHCPSnoopingTrust {
			lines = append(lines, "dhcp snooping trust")
		} else {
			lines = append(lines, "no dhcp snooping trust")
		}
	}
	for _, f := range []struct {
		line      string
		cur, want bool
	}{
		{ifRootProtect, current.STPRootProtect, desired.STPRootProtect},
		{ifBPDUGuard, current.STPBPDUGuard, desired.STPBPDUGuard},
		{ifAdminEdge, current.STPAdminEdgePort, desired.STPAdminEdgePort},
	} {
		switch {
		case f.cur == f.want:
		case f.want:
			lines = append(lines, f.line)
		default:
			lines = append(lines, "no "+f.line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "interface ethernet " + desired.Port + "\n" + strings.Join(lines, "\n") + "\nexit"
}
