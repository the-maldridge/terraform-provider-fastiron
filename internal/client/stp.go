package client

import (
	"fmt"
	"strconv"
	"strings"
)

// STP protocols, as the provider names them. 802.1D is FastIron's
// default for every VLAN and prints no line; 802.1w prints
// "spanning-tree 802-1w" in the VLAN block.
const (
	STP8021D = "802-1d"
	STP8021W = "802-1w"
)

// DefaultSTPPriority is the bridge priority a VLAN has with no
// "spanning-tree priority" line (8000 hex in "show span").
const DefaultSTPPriority = 32768

// STPConfig is the spanning tree of one VLAN, from the lines of its
// "vlan N" block, as recorded on icx00:
//
//	no spanning-tree                          (off)
//	spanning-tree 802-1w                      (rapid STP)
//	spanning-tree [802-1w] priority 4096
//	spanning-tree [802-1w] ethe 1/1/11 priority 64
type STPConfig struct {
	VLAN     int
	Disabled bool
	Protocol string
	Priority int
	// PortPriorities maps canonical ports to their priority; only ports
	// with a line are present.
	PortPriorities map[string]int
}

// DefaultSTP is the spanning tree of a VLAN with no spanning-tree lines.
func DefaultSTP(vlan int) STPConfig {
	return STPConfig{VLAN: vlan, Protocol: STP8021D, Priority: DefaultSTPPriority, PortPriorities: map[string]int{}}
}

// stpManaged are the spanning-tree words this parser reads; a line cut
// inside one of them is a half read.
var stpManaged = []string{"spanning-tree", "spanning-tree 802-1w", "spanning-tree priority", "spanning-tree 802-1w priority"}

// ParseRunningConfigSTP returns the spanning tree of every VLAN block of
// a "show running-config" output. Lines it does not manage (timers,
// "spanning-tree single" outside VLANs) are skipped.
func ParseRunningConfigSTP(output string) (map[int]STPConfig, error) {
	out := make(map[int]STPConfig)
	cur := -1
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			cur = -1
			if m := vlanHeaderRe.FindStringSubmatch(line); m != nil {
				id, _ := strconv.Atoi(m[1])
				cur = id
				out[id] = DefaultSTP(id)
			}
			continue
		}
		if cur < 0 {
			continue
		}
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "spanning-tree") && !strings.HasPrefix(t, "no spanning-tree") {
			continue
		}
		c := out[cur]
		switch {
		case t == "no spanning-tree":
			c.Disabled = true
		case t == "spanning-tree 802-1w":
			c.Protocol = STP8021W
		default:
			rest := strings.TrimPrefix(t, "spanning-tree ")
			rest = strings.TrimPrefix(rest, "802-1w ")
			if p, ok := strings.CutPrefix(rest, "priority "); ok {
				n, err := strconv.Atoi(p)
				if err != nil {
					return nil, halfRead(line)
				}
				c.Priority = n
				break
			}
			if list, ok := strings.CutPrefix(rest, "ethe"); ok {
				ports, prio, found := strings.Cut(list, " priority ")
				n, err := strconv.Atoi(prio)
				if !found || err != nil {
					return nil, halfRead(line)
				}
				refs, err := ParsePortList("ethe" + ports)
				if err != nil {
					return nil, halfRead(line)
				}
				m := make(map[string]int, len(c.PortPriorities)+len(refs))
				for k, v := range c.PortPriorities {
					m[k] = v
				}
				for _, r := range refs {
					m[r] = n
				}
				c.PortPriorities = m
				break
			}
			for _, k := range stpManaged {
				if strings.HasPrefix(k, t) || t == k {
					return nil, halfRead(line)
				}
			}
		}
		out[cur] = c
	}
	return out, nil
}

// BuildSTPConfig returns the lines, inside "vlan N" ... "exit", that
// take the VLAN's spanning tree from current to desired, or "" when
// they agree. Turning spanning tree on, or changing its protocol, resets
// the priorities to their defaults on the switch ("no spanning-tree
// 802-1w" dropped both priority lines on icx00), so they are sent again
// after it.
func BuildSTPConfig(current, desired STPConfig) string {
	var lines []string
	cur := current
	reset := func() {
		cur.Priority = DefaultSTPPriority
		cur.PortPriorities = map[string]int{}
	}
	switch {
	case desired.Disabled:
		if !current.Disabled {
			// icx00: "Error - cannot disable spanning-tree when IEEE
			// 802-1w is enabled on vlan 4000."
			if current.Protocol == STP8021W {
				lines = append(lines, "no spanning-tree 802-1w")
			}
			lines = append(lines, "no spanning-tree")
		}
		return wrapVLAN(desired.VLAN, lines)
	case current.Disabled:
		lines = append(lines, "spanning-tree")
		cur.Protocol = STP8021D
		reset()
	}
	if cur.Protocol != desired.Protocol {
		if desired.Protocol == STP8021W {
			lines = append(lines, "spanning-tree 802-1w")
		} else {
			lines = append(lines, "no spanning-tree 802-1w")
		}
		reset()
	}
	prefix := "spanning-tree"
	if desired.Protocol == STP8021W {
		prefix = "spanning-tree 802-1w"
	}
	if cur.Priority != desired.Priority {
		if desired.Priority == DefaultSTPPriority {
			lines = append(lines, fmt.Sprintf("no %s priority %d", prefix, cur.Priority))
		} else {
			lines = append(lines, fmt.Sprintf("%s priority %d", prefix, desired.Priority))
		}
	}
	ports := make([]string, 0, len(cur.PortPriorities)+len(desired.PortPriorities))
	seen := map[string]bool{}
	for _, m := range []map[string]int{cur.PortPriorities, desired.PortPriorities} {
		for p := range m {
			if !seen[p] {
				seen[p] = true
				ports = append(ports, p)
			}
		}
	}
	SortPorts(ports)
	for _, p := range ports {
		have, had := cur.PortPriorities[p]
		want, wanted := desired.PortPriorities[p]
		switch {
		case !wanted:
			lines = append(lines, fmt.Sprintf("no %s ethe %s priority %d", prefix, p, have))
		case !had || have != want:
			lines = append(lines, fmt.Sprintf("%s ethe %s priority %d", prefix, p, want))
		}
	}
	return wrapVLAN(desired.VLAN, lines)
}

func wrapVLAN(id int, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf("vlan %d\n%s\nexit", id, strings.Join(lines, "\n"))
}
