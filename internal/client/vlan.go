package client

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DefaultVLAN is the switch's default VLAN. It always exists, cannot be
// deleted, and holds every port that is untagged nowhere else. The
// running config lists none of those ports under it.
const DefaultVLAN = 1

// MaxVLAN is the highest VLAN id ("Valid range is between 1 and 4095").
const MaxVLAN = 4095

// maxLineLen is the longest line BuildVLANConfig sends. The limit of the
// switch is not measured; this is conservative.
const maxLineLen = 200

// VLANConfig is one port-based `vlan <id>` block of the running config.
type VLANConfig struct {
	ID   int
	Name string
	// Tagged and Untagged are the canonical, sorted member ports listed
	// in the block. Untagged does not hold the ports of the default VLAN
	// that are untagged nowhere else; see DefaultVLAN.
	Tagged   []string
	Untagged []string
	// TaggedLAGs and UntaggedLAGs are the sorted ids of the member LAGs
	// ("lag 10"). A port in a LAG is not listed itself: the switch moves
	// its membership to the LAG. They are nil when there are none.
	TaggedLAGs   []int
	UntaggedLAGs []int
	// Management is set by a "management-vlan" line in the block.
	Management bool
}

var vlanHeaderRe = regexp.MustCompile(`^vlan (\d+)(?: name (.+?))?(?: by (\S+))?$`)

// ParseRunningConfigVLANs parses the `vlan <id>` blocks of a "show
// running-config" output. Lines of a block that other resources own
// ("management-vlan" is read here, "default-gateway ... dynamic" and the
// like are not) are skipped; a member line that cannot be read is an
// error, because skipping it would drop ports from the VLAN.
func ParseRunningConfigVLANs(output string) (map[int]VLANConfig, error) {
	vlans := make(map[int]VLANConfig)
	var cur *VLANConfig
	flush := func() {
		if cur != nil {
			cur.Tagged = nonNil(cur.Tagged)
			cur.Untagged = nonNil(cur.Untagged)
			vlans[cur.ID] = *cur
			cur = nil
		}
	}
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			flush()
			if !strings.HasPrefix(line, "vlan ") {
				continue
			}
			m := vlanHeaderRe.FindStringSubmatch(line)
			if m == nil {
				return nil, halfRead(line)
			}
			if m[3] != "" && m[3] != "port" {
				return nil, fmt.Errorf("fastiron: %q: only port-based VLANs are supported", line)
			}
			id, err := strconv.Atoi(m[1])
			if err != nil || id < 1 || id > MaxVLAN {
				return nil, fmt.Errorf("fastiron: %q: VLAN id out of range 1-%d", line, MaxVLAN)
			}
			cur = &VLANConfig{ID: id, Name: m[2]}
			continue
		}
		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "management-vlan":
			cur.Management = true
		case strings.HasPrefix(trimmed, "management-vlan"):
			return nil, halfRead(line)
		case trimmed == "tagged" || trimmed == "untagged":
			return nil, halfRead(line)
		case strings.HasPrefix(trimmed, "tagged "), strings.HasPrefix(trimmed, "untagged "):
			kw, rest, _ := strings.Cut(trimmed, " ")
			ports, lags, err := ParseMemberList(rest)
			if err != nil {
				return nil, fmt.Errorf("fastiron: vlan %d: %q: %w", cur.ID, trimmed, err)
			}
			if kw == "tagged" {
				cur.Tagged = unionPorts(cur.Tagged, ports)
				cur.TaggedLAGs = unionInts(cur.TaggedLAGs, lags)
			} else {
				cur.Untagged = unionPorts(cur.Untagged, ports)
				cur.UntaggedLAGs = unionInts(cur.UntaggedLAGs, lags)
			}
		}
	}
	flush()
	return vlans, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// unionInts returns the sorted union of two id lists.
func unionInts(a, b []int) []int {
	seen := make(map[int]bool, len(a)+len(b))
	var out []int
	for _, list := range [][]int{a, b} {
		for _, n := range list {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

// IntDiff returns the ids to add to turn current into desired, and those
// to remove, both sorted.
func IntDiff(current, desired []int) (add, remove []int) {
	have := make(map[int]bool, len(current))
	for _, n := range current {
		have[n] = true
	}
	want := make(map[int]bool, len(desired))
	for _, n := range desired {
		want[n] = true
		if !have[n] {
			add = append(add, n)
		}
	}
	for _, n := range current {
		if !want[n] {
			remove = append(remove, n)
		}
	}
	sort.Ints(add)
	sort.Ints(remove)
	return add, remove
}

// lagCommands returns one "<cmd> lag N" line per LAG.
func lagCommands(cmd string, lags []int) []string {
	out := make([]string, len(lags))
	for i, n := range lags {
		out[i] = fmt.Sprintf("%s lag %d", cmd, n)
	}
	return out
}

// unionPorts returns the sorted union of two canonical port lists.
func unionPorts(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, p := range list {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	SortPorts(out)
	return out
}

// PortDiff returns the ports to add to turn current into desired, and
// those to remove. Both are sorted; the inputs are canonical.
func PortDiff(current, desired []string) (add, remove []string) {
	have := make(map[string]bool, len(current))
	for _, p := range current {
		have[p] = true
	}
	want := make(map[string]bool, len(desired))
	for _, p := range desired {
		want[p] = true
		if !have[p] {
			add = append(add, p)
		}
	}
	for _, p := range current {
		if !want[p] {
			remove = append(remove, p)
		}
	}
	SortPorts(add)
	SortPorts(remove)
	return add, remove
}

// BuildVLANConfig returns the configuration that takes the VLAN from
// current (nil if it does not exist) to desired. others is every VLAN of
// the running config, current included. It returns "" when nothing needs
// to change.
//
// FastIron refuses to make a port untagged in a second VLAN: it answers
// "Port(s) ethe 1/1/1  are already a member of VLAN 999". A port has to
// be dropped from its VLAN first, and Terraform may apply the two VLANs
// of such a move in either order. So the ports desired.Untagged adds
// that are untagged in another VLAN are first removed from that VLAN:
// the move happens wherever it is applied first, and the other VLAN's
// own update then finds nothing left to remove. The default VLAN is
// left out: its ports are not listed, and a port leaves it when it
// becomes untagged elsewhere.
//
// Within the VLAN's own block every removal precedes every addition, so
// a port can change between tagged and untagged. The block ends with
// "exit" so the next line starts from configuration mode proper.
func BuildVLANConfig(current *VLANConfig, desired VLANConfig, others map[int]VLANConfig) (string, error) {
	var curTagged, curUntagged []string
	var curTaggedLAGs, curUntaggedLAGs []int
	if current != nil {
		curTagged, curUntagged = current.Tagged, current.Untagged
		curTaggedLAGs, curUntaggedLAGs = current.TaggedLAGs, current.UntaggedLAGs
	}
	tagAdd, tagRemove := PortDiff(curTagged, desired.Tagged)
	untagAdd, untagRemove := PortDiff(curUntagged, desired.Untagged)
	lagTagAdd, lagTagRemove := IntDiff(curTaggedLAGs, desired.TaggedLAGs)
	lagUntagAdd, lagUntagRemove := IntDiff(curUntaggedLAGs, desired.UntaggedLAGs)

	var lines []string

	// Free the ports that are moving here from other VLANs.
	ids := make([]int, 0, len(others))
	for id := range others {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if id == desired.ID || id == DefaultVLAN {
			continue
		}
		var taken []string
		held := make(map[string]bool)
		for _, p := range others[id].Untagged {
			held[p] = true
		}
		for _, p := range untagAdd {
			if held[p] {
				taken = append(taken, p)
			}
		}
		heldLAG := make(map[int]bool)
		for _, n := range others[id].UntaggedLAGs {
			heldLAG[n] = true
		}
		var takenLAGs []int
		for _, n := range lagUntagAdd {
			if heldLAG[n] {
				takenLAGs = append(takenLAGs, n)
			}
		}
		if len(taken) == 0 && len(takenLAGs) == 0 {
			continue
		}
		cmds, err := portCommands("no untagged", taken)
		if err != nil {
			return "", err
		}
		lines = append(lines, fmt.Sprintf("vlan %d", id))
		lines = append(lines, cmds...)
		lines = append(lines, lagCommands("no untagged", takenLAGs)...)
		lines = append(lines, "exit")
	}

	var header string
	switch {
	case current == nil:
		header = fmt.Sprintf("vlan %d", desired.ID)
		if desired.Name != "" {
			header += " name " + desired.Name
		}
		header += " by port"
	case desired.Name != "" && desired.Name != current.Name:
		header = fmt.Sprintf("vlan %d name %s", desired.ID, desired.Name)
	default:
		header = fmt.Sprintf("vlan %d", desired.ID)
	}

	var body []string
	for _, step := range []struct {
		cmd   string
		ports []string
		lags  []int
	}{
		{"no tagged", tagRemove, lagTagRemove},
		{"no untagged", untagRemove, lagUntagRemove},
		{"tagged", tagAdd, lagTagAdd},
		{"untagged", untagAdd, lagUntagAdd},
	} {
		cmds, err := portCommands(step.cmd, step.ports)
		if err != nil {
			return "", err
		}
		body = append(body, cmds...)
		body = append(body, lagCommands(step.cmd, step.lags)...)
	}

	if current != nil && header == fmt.Sprintf("vlan %d", desired.ID) && len(body) == 0 {
		// Nothing changes in this VLAN; ports may still have been freed
		// from other ones, though that only happens with untagged adds.
		// (A LAG's own "tagged lag N" form is unverified on hardware.)
		return strings.Join(lines, "\n"), nil
	}
	lines = append(lines, header)
	lines = append(lines, body...)
	lines = append(lines, "exit")
	return strings.Join(lines, "\n"), nil
}

// portCommands returns "<cmd> ethe ..." lines for ports, split to fit a
// command line; none for no ports.
func portCommands(cmd string, ports []string) ([]string, error) {
	if len(ports) == 0 {
		return nil, nil
	}
	lists, err := FormatPortListLines(ports, maxLineLen-len(cmd)-1)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(lists))
	for i, l := range lists {
		out[i] = cmd + " " + l
	}
	return out, nil
}

// BuildVLANDelete returns the configuration that deletes a VLAN. The
// switch asks no confirmation; the VLAN's ports return to the default
// VLAN unless they are untagged elsewhere.
func BuildVLANDelete(id int) string {
	return fmt.Sprintf("no vlan %d", id)
}

// ManagementVLAN returns the id of the VLAN marked "management-vlan" in
// vlans, or 0 when none is. The switch has at most one; more than one is
// an error rather than a guess at which counts.
func ManagementVLAN(vlans map[int]VLANConfig) (int, error) {
	found := 0
	for id, v := range vlans {
		if !v.Management {
			continue
		}
		if found != 0 {
			a, b := min(found, id), max(found, id)
			return 0, fmt.Errorf("fastiron: VLANs %d and %d are both marked management-vlan", a, b)
		}
		found = id
	}
	return found, nil
}

// BuildManagementVLANConfig returns the configuration that marks VLAN id
// as the management VLAN, or, with set false, unmarks it. The VLAN must
// exist: "vlan N" would create it.
func BuildManagementVLANConfig(id int, set bool) string {
	cmd := "management-vlan"
	if !set {
		cmd = "no " + cmd
	}
	return fmt.Sprintf("vlan %d\n%s\nexit", id, cmd)
}
