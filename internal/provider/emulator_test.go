package provider

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// emulate makes f apply the configuration lines it receives to its
// "show running-config" output, for the commands modelled here, the way
// the switch records them. Lines it does not recognize are ignored.
// ignore lists lines the emulated switch accepts but does not act on, to
// test the provider's read-back checks.
//
// A line the switch would reject stops the input there, with what came
// before it applied, as a real session does. The rules modelled are the
// ones the switch's owner reported: a port cannot be made untagged in a
// VLAN while it is untagged in another one ("Port(s) ethe 1/1/1  are
// already a member of VLAN 999"), "no vlan N" asks no question, and the
// default VLAN lets go of a port without being asked (both checked on
// icx00). That a port already a member of the same VLAN is refused the
// same way is a guess. "management-vlan" marks the VLAN of the context,
// and is refused while another VLAN has the mark ("ERROR: MANAGEMENT
// VLAN has been configured as 10"), as recorded on icx00.
func emulate(f *fakeSwitch, ignore ...string) {
	f.onConfigErr = func(input string) error {
		rc := f.shows["show running-config"]
		defer func() { f.shows["show running-config"] = rc }()
		e := &emuVLANs{}
		for _, line := range strings.Split(input, "\n") {
			skip := false
			for _, ig := range ignore {
				skip = skip || line == ig
			}
			if skip {
				continue
			}
			var err error
			rc, err = e.apply(rc, line)
			if err != nil {
				return err
			}
		}
		return nil
	}
}

var (
	emuHostnameRe = regexp.MustCompile(`(?m)^hostname .*\r?\n`)
	emuVLANRe     = regexp.MustCompile(`^vlan (\d+)(?: name (.+?))?(?: by port)?$`)
	emuNoVLANRe   = regexp.MustCompile(`^no vlan (\d+)$`)
)

// emuVLANs is the state of one emulated session: the VLAN context the
// session is in.
type emuVLANs struct {
	ctx int
}

// emuVLAN is a VLAN block of the emulated config.
type emuVLAN struct {
	id       int
	name     string
	tagged   map[string]bool
	untagged map[string]bool
	// other are the block's lines this emulator does not model
	// ("management-vlan", "default-gateway ..."), kept as they are.
	other []string
}

func (e *emuVLANs) apply(rc, line string) (string, error) {
	switch {
	case strings.HasPrefix(line, "hostname "):
		rc = emuHostnameRe.ReplaceAllString(rc, "")
		return addRootLine(rc, line), nil
	case line == "no hostname":
		return emuHostnameRe.ReplaceAllString(rc, ""), nil
	case line == "exit":
		e.ctx = 0
		return rc, nil
	}
	if m := emuNoVLANRe.FindStringSubmatch(line); m != nil {
		id, _ := strconv.Atoi(m[1])
		vlans, rest := emuSplitVLANs(rc)
		delete(vlans, id)
		e.ctx = 0
		return emuJoinVLANs(rest, vlans), nil
	}
	if m := emuVLANRe.FindStringSubmatch(line); m != nil {
		id, _ := strconv.Atoi(m[1])
		if id < 1 || id > 4095 {
			return rc, fmt.Errorf("Error - Invalid vlan %d. Valid range is between 1 and 4095", id)
		}
		vlans, rest := emuSplitVLANs(rc)
		v := vlans[id]
		if v == nil {
			v = &emuVLAN{id: id, tagged: map[string]bool{}, untagged: map[string]bool{}}
			vlans[id] = v
		}
		if m[2] != "" {
			v.name = m[2]
		}
		e.ctx = id
		return emuJoinVLANs(rest, vlans), nil
	}
	if e.ctx == 0 {
		return rc, nil
	}
	if line == "management-vlan" || line == "no management-vlan" {
		vlans, rest := emuSplitVLANs(rc)
		for id, v := range vlans {
			if line == "management-vlan" && id != e.ctx && slices.Contains(v.other, "management-vlan") {
				return rc, fmt.Errorf("ERROR: MANAGEMENT VLAN has been configured as %d", id)
			}
		}
		v := vlans[e.ctx]
		v.other = slices.DeleteFunc(v.other, func(o string) bool { return o == "management-vlan" })
		if line == "management-vlan" {
			v.other = append([]string{"management-vlan"}, v.other...)
		}
		return emuJoinVLANs(rest, vlans), nil
	}
	kw, list, ok := strings.Cut(line, " ethe")
	if !ok {
		return rc, nil
	}
	list = "ethe" + list
	remove := strings.HasPrefix(kw, "no ")
	kw = strings.TrimPrefix(kw, "no ")
	if kw != "tagged" && kw != "untagged" {
		return rc, nil
	}
	ports, err := client.ParsePortList(list)
	if err != nil {
		return rc, fmt.Errorf("Invalid input -> %s", list)
	}
	vlans, rest := emuSplitVLANs(rc)
	v := vlans[e.ctx]
	set := v.tagged
	if kw == "untagged" {
		set = v.untagged
	}
	if remove {
		for _, p := range ports {
			delete(set, p)
		}
		return emuJoinVLANs(rest, vlans), nil
	}
	for _, p := range ports {
		if set[p] {
			return rc, fmt.Errorf("Port(s) ethe %s  are already a member of VLAN %d", p, v.id)
		}
		if kw == "untagged" {
			for id, o := range vlans {
				if id != v.id && id != client.DefaultVLAN && o.untagged[p] {
					return rc, fmt.Errorf("Port(s) ethe %s  are already a member of VLAN %d", p, id)
				}
			}
		}
	}
	for _, p := range ports {
		set[p] = true
	}
	return emuJoinVLANs(rest, vlans), nil
}

// emuSplitVLANs takes the VLAN blocks out of a running config. rest is
// the config around them with a marker where they were.
func emuSplitVLANs(rc string) (map[int]*emuVLAN, []string) {
	vlans := map[int]*emuVLAN{}
	var rest []string
	var cur *emuVLAN
	placed := false
	for _, line := range strings.Split(rc, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := regexp.MustCompile(`^vlan (\d+)`).FindStringSubmatch(line); m != nil && emuVLANRe.MatchString(line) {
			id, _ := strconv.Atoi(m[1])
			mm := emuVLANRe.FindStringSubmatch(line)
			cur = &emuVLAN{id: id, name: mm[2], tagged: map[string]bool{}, untagged: map[string]bool{}}
			vlans[id] = cur
			if !placed {
				rest = append(rest, "\x00vlans")
				placed = true
			}
			continue
		}
		if cur != nil && strings.HasPrefix(line, " ") {
			t := strings.TrimSpace(line)
			kw, list, _ := strings.Cut(t, " ")
			if kw == "tagged" || kw == "untagged" {
				ports, _ := client.ParsePortList(list)
				for _, p := range ports {
					if kw == "tagged" {
						cur.tagged[p] = true
					} else {
						cur.untagged[p] = true
					}
				}
			} else {
				cur.other = append(cur.other, t)
			}
			continue
		}
		if cur != nil && line == "!" {
			// The separator after a block belongs to it.
			cur = nil
			continue
		}
		cur = nil
		rest = append(rest, line)
	}
	return vlans, rest
}

// emuJoinVLANs renders the blocks back where emuSplitVLANs found them,
// or before the closing "end" when there were none.
func emuJoinVLANs(rest []string, vlans map[int]*emuVLAN) string {
	ids := make([]int, 0, len(vlans))
	for id := range vlans {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var block []string
	for _, id := range ids {
		v := vlans[id]
		h := fmt.Sprintf("vlan %d", id)
		if v.name != "" {
			h += " name " + v.name
		}
		block = append(block, h+" by port")
		for _, kw := range []string{"tagged", "untagged"} {
			set := v.tagged
			if kw == "untagged" {
				set = v.untagged
			}
			if len(set) == 0 {
				continue
			}
			ports := make([]string, 0, len(set))
			for p := range set {
				ports = append(ports, p)
			}
			l, _ := client.FormatPortList(ports)
			block = append(block, " "+kw+" "+l+" ")
		}
		for _, o := range v.other {
			block = append(block, " "+o)
		}
		block = append(block, "!")
	}
	var out []string
	placed := false
	for _, line := range rest {
		if line == "\x00vlans" {
			out = append(out, block...)
			placed = true
			continue
		}
		if !placed && line == "end" {
			out = append(out, block...)
			placed = true
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// addRootLine adds a root-level line just before the closing "end".
func addRootLine(rc, line string) string {
	i := strings.LastIndex(rc, "end")
	if i < 0 {
		return rc + line + "\n"
	}
	return rc[:i] + line + "\n" + rc[i:]
}
