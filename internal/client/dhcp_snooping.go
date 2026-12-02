package client

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// dhcpSnoopingVLANPrefix starts the running-config line that lists the
// VLANs with DHCP snooping on: "ip dhcp snooping vlan 10 15 25". The CLI
// also takes ranges ("vlan 10 to 20"), so the parser does too.
const dhcpSnoopingVLANPrefix = "ip dhcp snooping vlan"

// ParseRunningConfigDHCPSnooping returns the sorted VLANs with DHCP
// snooping on in a "show running-config" output; none is an empty
// slice. Every "ip dhcp snooping vlan" line counts, in case a long list
// is split. Other "ip dhcp snooping" lines (relay) are not read.
func ParseRunningConfigDHCPSnooping(output string) ([]int, error) {
	seen := make(map[int]bool)
	for _, line := range rootLines(output) {
		rest, ok := strings.CutPrefix(line, dhcpSnoopingVLANPrefix)
		if !ok || (rest != "" && rest[0] != ' ') {
			continue
		}
		ids, err := parseVLANList(rest)
		if err != nil || len(ids) == 0 {
			return nil, halfRead(line)
		}
		for _, id := range ids {
			seen[id] = true
		}
	}
	out := make([]int, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Ints(out)
	return out, nil
}

// parseVLANList parses "10 15 25" or "10 to 20 25" into VLAN ids.
func parseVLANList(s string) ([]int, error) {
	f := strings.Fields(s)
	var out []int
	for i := 0; i < len(f); i++ {
		a, err := vlanID(f[i])
		if err != nil {
			return nil, err
		}
		if i+2 < len(f) && f[i+1] == "to" {
			b, err := vlanID(f[i+2])
			if err != nil || b < a {
				return nil, fmt.Errorf("fastiron: bad VLAN range %s to %s", f[i], f[i+2])
			}
			for id := a; id <= b; id++ {
				out = append(out, id)
			}
			i += 2
			continue
		}
		if i+1 < len(f) && f[i+1] == "to" {
			return nil, fmt.Errorf("fastiron: VLAN range %s to has no end", f[i])
		}
		out = append(out, a)
	}
	return out, nil
}

func vlanID(s string) (int, error) {
	id, err := strconv.Atoi(s)
	if err != nil || id < 1 || id > MaxVLAN {
		return 0, fmt.Errorf("fastiron: %q is not a VLAN id 1-%d", s, MaxVLAN)
	}
	return id, nil
}

// BuildDHCPSnoopingConfig returns the configuration that turns DHCP
// snooping on for the VLANs of desired missing from current, and off for
// those of current missing from desired, one VLAN per line; "" when the
// two agree. The CLI takes a list in one line when adding; whether "no"
// does is not known, so neither relies on it.
func BuildDHCPSnoopingConfig(current, desired []int) string {
	have := make(map[int]bool, len(current))
	for _, id := range current {
		have[id] = true
	}
	want := make(map[int]bool, len(desired))
	for _, id := range desired {
		want[id] = true
	}
	var lines []string
	for _, id := range sortedInts(current) {
		if !want[id] {
			lines = append(lines, fmt.Sprintf("no %s %d", dhcpSnoopingVLANPrefix, id))
		}
	}
	for _, id := range sortedInts(desired) {
		if !have[id] {
			lines = append(lines, fmt.Sprintf("%s %d", dhcpSnoopingVLANPrefix, id))
		}
	}
	return strings.Join(lines, "\n")
}

func sortedInts(s []int) []int {
	out := append([]int(nil), s...)
	sort.Ints(out)
	return out
}
