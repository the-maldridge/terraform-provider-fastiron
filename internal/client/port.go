package client

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// A port reference is "unit/slot/port" ("1/1/12"), the form FastIron
// uses everywhere: stack unit, module slot, port on the module. The
// canonical string has no leading zeros. Parsing and formatting go
// through this file so the rest of the provider never builds one by hand.
//
// The bounds are generous sanity limits (a stack holds up to 12 units),
// not what a given chassis has: a port that does not exist is the
// switch's to reject.
const (
	MaxPortUnit = 12
	MaxPortSlot = 8
	MaxPortNum  = 128
)

// Port is a parsed port reference.
type Port struct {
	Unit, Slot, Num int
}

// String returns the canonical reference.
func (p Port) String() string {
	return fmt.Sprintf("%d/%d/%d", p.Unit, p.Slot, p.Num)
}

func (p Port) less(q Port) bool {
	switch {
	case p.Unit != q.Unit:
		return p.Unit < q.Unit
	case p.Slot != q.Slot:
		return p.Slot < q.Slot
	}
	return p.Num < q.Num
}

// ParsePort parses one port reference such as "1/1/12". Leading zeros
// are accepted and dropped.
func ParsePort(s string) (Port, error) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return Port{}, fmt.Errorf("fastiron: invalid port %q (want unit/slot/port, such as 1/1/12)", s)
	}
	var n [3]int
	for i, part := range parts {
		v, err := strconv.Atoi(part)
		if err != nil || part == "" || strings.ContainsAny(part, "+-") {
			return Port{}, fmt.Errorf("fastiron: invalid port %q (want unit/slot/port, such as 1/1/12)", s)
		}
		n[i] = v
	}
	for i, lim := range [3]struct {
		name string
		max  int
	}{{"unit", MaxPortUnit}, {"slot", MaxPortSlot}, {"port", MaxPortNum}} {
		if n[i] < 1 || n[i] > lim.max {
			return Port{}, fmt.Errorf("fastiron: port %q: %s %d out of range 1-%d", s, lim.name, n[i], lim.max)
		}
	}
	return Port{n[0], n[1], n[2]}, nil
}

// ParsePortRef returns the canonical form of a port reference.
func ParsePortRef(s string) (string, error) {
	p, err := ParsePort(s)
	if err != nil {
		return "", err
	}
	return p.String(), nil
}

// SortPorts sorts canonical port references in place, numerically
// ("1/1/2" before "1/1/10"). References that do not parse sort last, in
// string order.
func SortPorts(refs []string) {
	sort.SliceStable(refs, func(i, j int) bool {
		a, errA := ParsePort(refs[i])
		b, errB := ParsePort(refs[j])
		switch {
		case errA != nil && errB != nil:
			return refs[i] < refs[j]
		case errA != nil:
			return false
		case errB != nil:
			return true
		}
		return a.less(b)
	})
}

// ParsePortList parses the port list of a configuration line, as in
// "ethe 1/1/1 to 1/1/3 ethe 1/1/12 ethe 1/3/1 to 1/3/2 ": "ethe" or
// "ethernet" introduces each port or "A to B" range. It returns sorted,
// de-duplicated canonical references.
//
// A range is expanded only within one unit and slot. A range across
// slots would need to know how many ports each slot has, which the
// running config does not say, so it is an error rather than a guess. An
// empty list and any word the grammar does not know are errors too: a
// line half read must not look like fewer ports.
func ParsePortList(s string) ([]string, error) {
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil, fmt.Errorf("fastiron: empty port list")
	}
	seen := make(map[Port]bool)
	var ports []Port
	add := func(p Port) {
		if !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	for i := 0; i < len(words); {
		if w := strings.ToLower(words[i]); w != "ethe" && w != "ethernet" {
			return nil, fmt.Errorf("fastiron: port list %q: unexpected %q (want ethe)", strings.TrimSpace(s), words[i])
		}
		if i+1 >= len(words) {
			return nil, fmt.Errorf("fastiron: port list %q: ethe without a port", strings.TrimSpace(s))
		}
		lo, err := ParsePort(words[i+1])
		if err != nil {
			return nil, err
		}
		i += 2
		if i < len(words) && strings.EqualFold(words[i], "to") {
			if i+1 >= len(words) {
				return nil, fmt.Errorf("fastiron: port list %q: to without a port", strings.TrimSpace(s))
			}
			hi, err := ParsePort(words[i+1])
			if err != nil {
				return nil, err
			}
			i += 2
			if lo.Unit != hi.Unit || lo.Slot != hi.Slot {
				return nil, fmt.Errorf("fastiron: port range %s to %s crosses modules; cannot expand it without the module's port count", lo, hi)
			}
			if lo.Num > hi.Num {
				return nil, fmt.Errorf("fastiron: port range %s to %s is backwards", lo, hi)
			}
			for n := lo.Num; n <= hi.Num; n++ {
				add(Port{lo.Unit, lo.Slot, n})
			}
			continue
		}
		add(lo)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].less(ports[j]) })
	out := make([]string, len(ports))
	for i, p := range ports {
		out[i] = p.String()
	}
	return out, nil
}

// portRuns returns the runs FormatPortList joins: one "ethe A" or
// "ethe A to B" per run of consecutive ports on a module.
func portRuns(refs []string) ([]string, error) {
	ports := make([]Port, 0, len(refs))
	seen := make(map[Port]bool)
	for _, ref := range refs {
		p, err := ParsePort(ref)
		if err != nil {
			return nil, err
		}
		if !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].less(ports[j]) })
	var runs []string
	for i := 0; i < len(ports); {
		j := i
		for j+1 < len(ports) && ports[j+1].Unit == ports[i].Unit && ports[j+1].Slot == ports[i].Slot && ports[j+1].Num == ports[j].Num+1 {
			j++
		}
		if j == i {
			runs = append(runs, "ethe "+ports[i].String())
		} else {
			runs = append(runs, "ethe "+ports[i].String()+" to "+ports[j].String())
		}
		i = j + 1
	}
	return runs, nil
}

// FormatPortList formats port references as a configuration port list:
// consecutive ports on one module collapse to a range ("ethe 1/1/1 to
// 1/1/3"), each run introduced by "ethe", in port order. Duplicates are
// collapsed. It is the inverse of ParsePortList, and what the switch
// prints. An empty list formats as "".
func FormatPortList(refs []string) (string, error) {
	runs, err := portRuns(refs)
	if err != nil {
		return "", err
	}
	return strings.Join(runs, " "), nil
}

// FormatPortListLines is FormatPortList split over as many lines as it
// takes to keep each at most maxLen characters, never splitting a run.
// A command line has a length limit; a VLAN with ports scattered over a
// whole stack can exceed it. (The limit of FastIron is not measured:
// callers pass a conservative one.) A run longer than maxLen gets a
// line of its own.
func FormatPortListLines(refs []string, maxLen int) ([]string, error) {
	runs, err := portRuns(refs)
	if err != nil {
		return nil, err
	}
	var lines []string
	cur := ""
	for _, run := range runs {
		switch {
		case cur == "":
			cur = run
		case len(cur)+1+len(run) <= maxLen:
			cur += " " + run
		default:
			lines = append(lines, cur)
			cur = run
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines, nil
}

// ParseMemberList parses the member list of a VLAN line, which mixes
// ports and LAGs: "ethe 1/1/4 to 1/1/8 ethe 1/1/11 lag 10", as icx00
// prints a VLAN one of whose LAGs holds 1/1/9 and 1/1/10. A LAG is "lag
// N" or "lag N to M". It returns sorted canonical ports (as
// ParsePortList) and sorted, de-duplicated LAG ids; either may be
// empty, not both.
func ParseMemberList(s string) (ports []string, lags []int, err error) {
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil, nil, fmt.Errorf("fastiron: empty member list")
	}
	var eth []string
	seen := make(map[int]bool)
	for i := 0; i < len(words); {
		if !strings.EqualFold(words[i], "lag") {
			eth = append(eth, words[i])
			i++
			continue
		}
		if i+1 >= len(words) {
			return nil, nil, fmt.Errorf("fastiron: member list %q: lag without an id", strings.TrimSpace(s))
		}
		lo, err := strconv.Atoi(words[i+1])
		if err != nil || lo < 1 {
			return nil, nil, fmt.Errorf("fastiron: member list %q: bad lag id %q", strings.TrimSpace(s), words[i+1])
		}
		hi := lo
		i += 2
		if i < len(words) && strings.EqualFold(words[i], "to") {
			if i+1 >= len(words) {
				return nil, nil, fmt.Errorf("fastiron: member list %q: to without a lag id", strings.TrimSpace(s))
			}
			if hi, err = strconv.Atoi(words[i+1]); err != nil || hi < lo {
				return nil, nil, fmt.Errorf("fastiron: member list %q: bad lag range", strings.TrimSpace(s))
			}
			i += 2
		}
		for n := lo; n <= hi; n++ {
			if !seen[n] {
				seen[n] = true
				lags = append(lags, n)
			}
		}
	}
	if len(eth) > 0 {
		if ports, err = ParsePortList(strings.Join(eth, " ")); err != nil {
			return nil, nil, err
		}
	}
	sort.Ints(lags)
	return ports, lags, nil
}
