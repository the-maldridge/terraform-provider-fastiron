package client

import (
	"fmt"
	"strconv"
	"strings"
)

// IGMP snooping modes of a VLAN, as icx00's "multicast ?" lists them in
// a VLAN: "passive" listens for IGMP, "active" also sends queries.
var IGMPModes = []string{"passive", "active"}

// IGMPConfig is the IGMP snooping of one VLAN, from its "vlan N" block,
// as recorded on icx00 in VLAN 25:
//
//	multicast passive
//	multicast version 3
type IGMPConfig struct {
	VLAN int
	// Mode is "", "passive" or "active".
	Mode string
	// Version is 2 or 3, 0 when there is no version line (the global
	// default, version 2).
	Version int
}

// ParseRunningConfigIGMP returns the IGMP snooping of every VLAN block
// of a "show running-config" output. Other "multicast" lines of a VLAN
// (router ports, static groups, tracking, ...) are not read.
func ParseRunningConfigIGMP(output string) (map[int]IGMPConfig, error) {
	out := make(map[int]IGMPConfig)
	cur := -1
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			cur = -1
			if m := vlanHeaderRe.FindStringSubmatch(line); m != nil {
				cur, _ = strconv.Atoi(m[1])
				out[cur] = IGMPConfig{VLAN: cur}
			}
			continue
		}
		t := strings.TrimSpace(line)
		if cur < 0 || !strings.HasPrefix(t, "multicast") {
			continue
		}
		c := out[cur]
		switch {
		case t == "multicast passive":
			c.Mode = "passive"
		case t == "multicast active":
			c.Mode = "active"
		case strings.HasPrefix(t, "multicast version "):
			n, err := strconv.Atoi(strings.TrimPrefix(t, "multicast version "))
			if err != nil || (n != 2 && n != 3) {
				return nil, halfRead(line)
			}
			c.Version = n
		default:
			for _, k := range []string{"multicast passive", "multicast active", "multicast version"} {
				if strings.HasPrefix(k, t) {
					return nil, halfRead(line)
				}
			}
		}
		out[cur] = c
	}
	return out, nil
}

// BuildIGMPConfig returns the lines, inside "vlan N" ... "exit", that
// take the VLAN's IGMP snooping from current to desired, or "" when
// they agree. A mode is removed before another is set, though on icx00
// "multicast active" also replaced "multicast passive" by itself. A
// version line outlives the mode, so it is removed on its own.
func BuildIGMPConfig(current, desired IGMPConfig) string {
	var lines []string
	if current.Version != desired.Version {
		if desired.Version == 0 {
			lines = append(lines, fmt.Sprintf("no multicast version %d", current.Version))
		} else {
			lines = append(lines, fmt.Sprintf("multicast version %d", desired.Version))
		}
	}
	if current.Mode != desired.Mode {
		if current.Mode != "" {
			lines = append(lines, "no multicast "+current.Mode)
		}
		if desired.Mode != "" {
			lines = append(lines, "multicast "+desired.Mode)
		}
	}
	return wrapVLAN(desired.VLAN, lines)
}
