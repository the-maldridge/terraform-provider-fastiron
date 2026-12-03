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
	clear(emuCommunities)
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
			if strings.HasPrefix(line, "username ") || strings.HasPrefix(line, "no username ") {
				rc = emuUser(f, rc, line)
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
	// iface is the port of an "interface ethernet" context, or "".
	iface string
	// lag is the name of a "lag" context, or "".
	lag string
	// ntp is set in the "ntp" context.
	ntp bool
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
	case strings.HasPrefix(line, "ip dhcp snooping vlan "), strings.HasPrefix(line, "no ip dhcp snooping vlan "):
		return emuDHCPSnooping(rc, line)
	case strings.HasPrefix(line, "manager "), strings.HasPrefix(line, "no manager "):
		return emuManager(rc, line)
	case emuServiceDefaults[strings.TrimPrefix(line, "no ")] != nil:
		return emuManagementService(rc, line), nil
	case strings.HasPrefix(line, "aaa "), strings.HasPrefix(line, "no aaa "), line == "enable aaa console", line == "no enable aaa console":
		return emuAAA(rc, line), nil
	case strings.HasPrefix(line, "enable super-user-password "):
		// The switch prints only dots, as icx00 does.
		return addRootLine(emuDropRoot(rc, "enable super-user-password "), "enable super-user-password ....."), nil
	case line == "no enable super-user-password":
		return emuDropRoot(rc, "enable super-user-password "), nil
	case strings.HasPrefix(line, "clock timezone "):
		rc = emuDropRoot(rc, "clock timezone ")
		if line == "clock timezone gmt gmt+00" {
			return rc, nil
		}
		f := strings.Fields(strings.TrimPrefix(line, "clock timezone "))
		// Printed in the switch's case: "us Pacific", "gmt GMT-08".
		zone := strings.ToUpper(f[1][:1]) + f[1][1:]
		if f[0] != "us" {
			zone = strings.ToUpper(f[1])
		}
		return addRootLine(rc, "clock timezone "+f[0]+" "+zone), nil
	case strings.HasPrefix(line, "snmp-server community "):
		// Printed masked, as on icx00; the string is kept out of sight in
		// emuCommunities so "no" can tell whether it exists.
		f := strings.Fields(line)
		key := f[2] + " " + f[3]
		if !emuCommunities[key] {
			emuCommunities[key] = true
			rc = addRootLine(rc, "snmp-server community ..... "+f[3])
		}
		return rc, nil
	case strings.HasPrefix(line, "no snmp-server community "):
		f := strings.Fields(line)
		key := f[3] + " " + f[4]
		if !emuCommunities[key] {
			// Not recorded on icx00: an assumed refusal.
			return rc, fmt.Errorf("bowden: device rejected %q: Error - community not found", line)
		}
		delete(emuCommunities, key)
		return strings.Replace(rc, "snmp-server community ..... "+f[4]+"\n", "", 1), nil
	case line == "clock summer-time":
		return addRootLine(emuDropRoot(rc, "clock summer-time"), line), nil
	case line == "no clock summer-time":
		return emuDropRoot(rc, "clock summer-time"), nil
	case line == "ntp":
		e.ctx, e.iface, e.lag, e.ntp = 0, "", "", true
		if !strings.Contains(rc, "\nntp\n") {
			rc = addRootLine(rc, "ntp\n!")
		}
		return rc, nil
	case line == "no ntp":
		return strings.Replace(rc, "\nntp\n!\n", "\n", 1), nil
	case e.ntp && line != "exit":
		return emuNTPServer(rc, line), nil
	case line == "exit":
		e.ctx, e.iface, e.lag, e.ntp = 0, "", "", false
		return rc, nil
	case strings.HasPrefix(line, "lag "), strings.HasPrefix(line, "no lag "):
		e.ctx, e.iface = 0, ""
		return e.lagLine(rc, line)
	case e.lag != "":
		return e.lagLine(rc, line)
	case strings.HasPrefix(line, "interface ethernet "):
		port, err := client.ParsePortRef(strings.TrimPrefix(line, "interface ethernet "))
		if err != nil {
			return rc, fmt.Errorf("Invalid input -> %s", strings.TrimPrefix(line, "interface ethernet "))
		}
		e.ctx, e.iface = 0, port
		return rc, nil
	case e.iface != "":
		return emuInterface(rc, e.iface, line), nil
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
		e.ctx, e.iface = id, ""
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
	if strings.HasPrefix(line, "multicast ") || strings.HasPrefix(line, "no multicast ") {
		// Each line is added or removed as it is, as recorded on icx00.
		vlans, rest := emuSplitVLANs(rc)
		v := vlans[e.ctx]
		if l, ok := strings.CutPrefix(line, "no "); ok {
			v.other = slices.DeleteFunc(v.other, func(x string) bool { return x == l })
		} else {
			v.other = append(slices.DeleteFunc(v.other, func(x string) bool {
				return strings.HasPrefix(line, "multicast version ") && strings.HasPrefix(x, "multicast version ")
			}), line)
		}
		return emuJoinVLANs(rest, vlans), nil
	}
	if strings.HasPrefix(line, "spanning-tree") || strings.HasPrefix(line, "no spanning-tree") {
		vlans, rest := emuSplitVLANs(rc)
		v := vlans[e.ctx]
		if line == "no spanning-tree" && slices.Contains(v.other, "spanning-tree 802-1w") {
			return rc, fmt.Errorf("Error - cannot disable spanning-tree when IEEE 802-1w is enabled on vlan %d.", v.id)
		}
		v.other = emuSTP(v.other, line)
		return emuJoinVLANs(rest, vlans), nil
	}
	kw, list, ok := strings.Cut(line, " ethe")
	if ok {
		list = "ethe" + list
	} else if kw, list, ok = strings.Cut(line, " lag "); ok {
		list = "lag " + list
	} else {
		return rc, nil
	}
	remove := strings.HasPrefix(kw, "no ")
	kw = strings.TrimPrefix(kw, "no ")
	if kw != "tagged" && kw != "untagged" {
		return rc, nil
	}
	ports, err := emuMembers(list)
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
				ports, _ := emuMembers(list)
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
			var lags []int
			for p := range set {
				if n, ok := strings.CutPrefix(p, "lag "); ok {
					id, _ := strconv.Atoi(n)
					lags = append(lags, id)
					continue
				}
				ports = append(ports, p)
			}
			l, _ := client.FormatPortList(ports)
			sort.Ints(lags)
			for _, id := range lags {
				l = strings.TrimSpace(l + fmt.Sprintf(" lag %d", id))
			}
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

// emuInterface applies one line of an "interface ethernet" context to
// the port's block: port-name, disable/enable, speed-duplex and dhcp
// snooping trust.
// The block lists port-name, disable, then the rest, and disappears
// when nothing is left in it, as on icx00.
func emuInterface(rc, port, line string) string {
	header := "interface ethernet " + port
	lines := strings.Split(rc, "\n")
	start, end := -1, -1
	for i, l := range lines {
		if strings.TrimRight(l, "\r ") == header {
			start, end = i, i+1
			for end < len(lines) && strings.HasPrefix(lines[end], " ") {
				end++
			}
			break
		}
	}
	var body []string
	if start >= 0 {
		for _, l := range lines[start+1 : end] {
			body = append(body, strings.TrimSpace(l))
		}
	}
	drop := func(match func(string) bool) { body = slices.DeleteFunc(body, match) }
	switch {
	case strings.HasPrefix(line, "port-name "):
		drop(func(l string) bool { return strings.HasPrefix(l, "port-name ") })
		body = append([]string{line}, body...)
	case line == "no port-name":
		drop(func(l string) bool { return strings.HasPrefix(l, "port-name ") })
	case line == "disable":
		if !slices.Contains(body, "disable") {
			i := 0
			if len(body) > 0 && strings.HasPrefix(body[0], "port-name ") {
				i = 1
			}
			body = slices.Insert(body, i, "disable")
		}
	case line == "enable":
		drop(func(l string) bool { return l == "disable" })
	case strings.HasPrefix(line, "speed-duplex "):
		drop(func(l string) bool { return strings.HasPrefix(l, "speed-duplex ") })
		i := 0
		for i < len(body) && (strings.HasPrefix(body[i], "port-name ") || body[i] == "disable") {
			i++
		}
		body = slices.Insert(body, i, line)
	case strings.HasPrefix(line, "no speed-duplex "):
		drop(func(l string) bool { return l == strings.TrimPrefix(line, "no ") })
	case line == "dhcp snooping trust":
		if !slices.Contains(body, line) {
			body = append(body, line)
		}
	case line == "no dhcp snooping trust":
		drop(func(l string) bool { return l == "dhcp snooping trust" })
	case line == "spanning-tree root-protect", line == "stp-bpdu-guard", line == "spanning-tree 802-1w admin-edge-port":
		if !slices.Contains(body, line) {
			body = append(body, line)
		}
	case line == "no spanning-tree root-protect", line == "no stp-bpdu-guard", line == "no spanning-tree 802-1w admin-edge-port":
		drop(func(l string) bool { return l == strings.TrimPrefix(line, "no ") })
	default:
		return rc
	}
	var block []string
	if len(body) > 0 {
		block = append(block, header)
		for _, l := range body {
			block = append(block, " "+l)
		}
	}
	if start >= 0 {
		// Take the block's "!" separator with it when it goes.
		if len(block) == 0 && end < len(lines) && strings.TrimRight(lines[end], "\r") == "!" {
			end++
		}
		lines = slices.Concat(lines[:start], block, lines[end:])
		return strings.Join(lines, "\n")
	}
	if len(block) == 0 {
		return rc
	}
	return addRootLine(rc, strings.Join(block, "\n")+"\n!")
}

var emuSnoopingRe = regexp.MustCompile(`(?m)^ip dhcp snooping vlan .*\r?\n`)

// emuDHCPSnooping applies "[no] ip dhcp snooping vlan N..." to the one
// "ip dhcp snooping vlan" line, which lists the VLANs in order as
// icx00 prints them ("ip dhcp snooping vlan 10 15 25 "), and goes when
// none is left. A VLAN that does not exist is accepted, as on icx00.
func emuDHCPSnooping(rc, line string) (string, error) {
	have, err := client.ParseRunningConfigDHCPSnooping(rc)
	if err != nil {
		return rc, err
	}
	remove := strings.HasPrefix(line, "no ")
	var ids []int
	for _, f := range strings.Fields(strings.TrimPrefix(strings.TrimPrefix(line, "no "), "ip dhcp snooping vlan ")) {
		id, err := strconv.Atoi(f)
		if err != nil {
			return rc, fmt.Errorf("Invalid input -> %s", f)
		}
		ids = append(ids, id)
	}
	set := map[int]bool{}
	for _, id := range have {
		set[id] = true
	}
	for _, id := range ids {
		set[id] = !remove
	}
	var list []string
	for id := 1; id <= client.MaxVLAN; id++ {
		if set[id] {
			list = append(list, strconv.Itoa(id))
		}
	}
	rc = emuSnoopingRe.ReplaceAllString(rc, "")
	if len(list) == 0 {
		return rc, nil
	}
	return addRootLine(rc, "ip dhcp snooping vlan "+strings.Join(list, " ")+" "), nil
}

// emuAAA applies an AAA line. A list line replaces the list of the same
// kind ("aaa authentication login default ..."), as on icx00; "no"
// removes the line it names (icx00 took the full list after "no"; the
// emulator does not insist on it). Other lines are added or removed as
// they are.
func emuAAA(rc, line string) string {
	remove := strings.HasPrefix(line, "no ")
	line = strings.TrimPrefix(line, "no ")
	key := line
	for _, list := range []string{"aaa authentication login default", "aaa authentication web-server default"} {
		if strings.HasPrefix(line, list+" ") {
			key = list + " "
		}
	}
	var kept []string
	for _, l := range strings.SplitAfter(rc, "\n") {
		t := strings.TrimRight(l, "\r\n ")
		if t == key || (strings.HasSuffix(key, " ") && strings.HasPrefix(t, key)) {
			continue
		}
		kept = append(kept, l)
	}
	rc = strings.Join(kept, "")
	if remove {
		return rc
	}
	return addRootLine(rc, line)
}

// emuServiceDefaults gives each management service line its firmware
// default (on or off).
var emuServiceDefaults = map[string]*bool{
	"telnet server":        &emuOn,
	"web-management http":  &emuOn,
	"web-management https": &emuOff,
}

var emuOn, emuOff = true, false

// emuManagementService switches a service; only a state that differs
// from the default prints, as on icx00.
func emuManagementService(rc, line string) string {
	name := strings.TrimPrefix(line, "no ")
	on := !strings.HasPrefix(line, "no ")
	var kept []string
	for _, l := range strings.SplitAfter(rc, "\n") {
		t := strings.TrimRight(l, "\r\n ")
		if t == name || t == "no "+name {
			continue
		}
		kept = append(kept, l)
	}
	rc = strings.Join(kept, "")
	if on == *emuServiceDefaults[name] {
		return rc
	}
	return addRootLine(rc, line)
}

var emuUserRe = regexp.MustCompile(`^username (\S+) privilege (\d+) password 8 (\S+)$`)

// emuUser applies "username N privilege P password 8 H" or "no username
// N" to both "show users" and the running config, which masks the hash
// and leaves out privilege 0, as on icx00.
func emuUser(f *fakeSwitch, rc, line string) string {
	name, priv, hash := "", "", ""
	if m := emuUserRe.FindStringSubmatch(line); m != nil {
		name, priv, hash = m[1], m[2], m[3]
	} else {
		name = strings.TrimPrefix(line, "no username ")
	}
	drop := func(text, prefix string) string {
		var kept []string
		for _, l := range strings.SplitAfter(text, "\n") {
			if !strings.HasPrefix(l, prefix) {
				kept = append(kept, l)
			}
		}
		return strings.Join(kept, "")
	}
	users := drop(f.shows["show users"], fmt.Sprintf("%-48s", name))
	rc = drop(rc, "username "+name+" ")
	if hash != "" {
		users = strings.TrimRight(users, "\r\n") + "\r\n" + fmt.Sprintf("%-48s%-35s%-10s%-5s%s", name, hash, "enabled", priv, "enabled  Never") + "\r\n"
		rcLine := "username " + name + " password ....."
		if priv != "0" {
			rcLine = "username " + name + " privilege " + priv + " password ....."
		}
		rc = addRootLine(rc, rcLine)
	}
	f.shows["show users"] = users
	return rc
}

// emuManager applies a manager line as icx00 does: "manager disable",
// "manager registrar [HOST]" (replacing the line), "no manager
// registrar", and "[no] manager port-list ...", which is refused unless
// the agent is disabled.
func emuManager(rc, line string) (string, error) {
	remove := strings.HasPrefix(line, "no ")
	body := strings.TrimPrefix(line, "no ")
	key := body
	for _, k := range []string{"manager registrar", "manager port-list"} {
		if body == k || strings.HasPrefix(body, k+" ") {
			key = k
		}
	}
	if key == "manager port-list" && !regexp.MustCompile(`(?m)^manager disable\r?$`).MatchString(rc) {
		return rc, fmt.Errorf("SZ is not in disabled state so unable to configure")
	}
	var kept []string
	for _, l := range strings.SplitAfter(rc, "\n") {
		t := strings.TrimRight(l, "\r\n ")
		if t == key || strings.HasPrefix(t, key+" ") {
			continue
		}
		kept = append(kept, l)
	}
	rc = strings.Join(kept, "")
	if remove {
		return rc, nil
	}
	return addRootLine(rc, body), nil
}

// emuMembers reads a VLAN member list into the emulator's member keys:
// ports as themselves, LAGs as "lag N".
func emuMembers(list string) ([]string, error) {
	ports, lags, err := client.ParseMemberList(list)
	if err != nil {
		return nil, err
	}
	for _, id := range lags {
		ports = append(ports, fmt.Sprintf("lag %d", id))
	}
	return ports, nil
}

var emuLAGRe = regexp.MustCompile(`^(no )?lag (\S+)(?: (static|dynamic) id (\d+))?$`)

// lagLine applies a LAG line as icx00 does: "lag NAME TYPE id N" creates
// the LAG and enters it, "lag NAME" enters it, "ports ..." adds members
// (moving their VLAN membership to the LAG), "no ports ..." removes
// them (they return to the LAG's VLANs, disabled), and "no lag NAME TYPE
// id N" deletes it.
func (e *emuVLANs) lagLine(rc, line string) (string, error) {
	lags, err := client.ParseRunningConfigLAGs(rc)
	if err != nil {
		return rc, err
	}
	if m := emuLAGRe.FindStringSubmatch(line); m != nil {
		name := m[2]
		l, exists := lags[name]
		switch {
		case m[1] != "":
			delete(lags, name)
			e.lag = ""
		case m[3] == "" && !exists:
			return rc, fmt.Errorf("Error - LAG %s does not exist", name)
		case m[3] != "" && !exists:
			id, _ := strconv.Atoi(m[4])
			if _, taken := client.LAGByID(lags, id); taken {
				return rc, fmt.Errorf("Error - LAG id %d is already in use", id)
			}
			lags[name] = client.LAGConfig{Name: name, Type: m[3], ID: id, Ports: []string{}}
			e.lag = name
		case m[3] != "" && (l.Type != m[3] || strconv.Itoa(l.ID) != m[4]):
			return rc, fmt.Errorf("Error - LAG %s exists with other settings", name)
		default:
			e.lag = name
		}
		return emuRenderLAGs(rc, lags), nil
	}
	remove := strings.HasPrefix(line, "no ports ")
	list, ok := strings.CutPrefix(strings.TrimPrefix(line, "no "), "ports ")
	if !ok {
		return rc, nil
	}
	ports, err := client.ParsePortList(list)
	if err != nil {
		return rc, fmt.Errorf("Invalid input -> %s", list)
	}
	l := lags[e.lag]
	key := fmt.Sprintf("lag %d", l.ID)
	vlans, rest := emuSplitVLANs(rc)
	if remove {
		// The second result of PortDiff is what stays: the members not
		// being removed.
		_, kept := client.PortDiff(l.Ports, ports)
		l.Ports = kept
		left := len(l.Ports) > 0
		for _, v := range vlans {
			for _, set := range []map[string]bool{v.tagged, v.untagged} {
				if set[key] {
					for _, p := range ports {
						set[p] = true
					}
					if !left {
						delete(set, key)
					}
				}
			}
		}
		lags[e.lag] = l
		rc = emuRenderLAGs(emuJoinVLANs(rest, vlans), lags)
		for _, p := range ports {
			rc = emuInterface(rc, p, "disable")
		}
		return rc, nil
	}
	for _, v := range vlans {
		for _, set := range []map[string]bool{v.tagged, v.untagged} {
			moved := false
			for _, p := range ports {
				if set[p] {
					delete(set, p)
					moved = true
				}
			}
			if moved {
				set[key] = true
			}
		}
	}
	l.Ports = append(append([]string{}, l.Ports...), ports...)
	client.SortPorts(l.Ports)
	lags[e.lag] = l
	return emuRenderLAGs(emuJoinVLANs(rest, vlans), lags), nil
}

// emuRenderLAGs replaces the LAG blocks of rc with lags, placed before
// the first VLAN block as on icx00.
func emuRenderLAGs(rc string, lags map[string]client.LAGConfig) string {
	var kept []string
	in := false
	for _, line := range strings.SplitAfter(rc, "\n") {
		t := strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(t, "lag "):
			in = true
			continue
		case in && (strings.HasPrefix(t, " ") || t == "!"):
			if t == "!" {
				in = false
			}
			continue
		}
		in = false
		kept = append(kept, line)
	}
	names := make([]string, 0, len(lags))
	for n := range lags {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return lags[names[i]].ID < lags[names[j]].ID })
	var block string
	for _, n := range names {
		l := lags[n]
		block += fmt.Sprintf("lag %s %s id %d\n", l.Name, l.Type, l.ID)
		if len(l.Ports) > 0 {
			ps, _ := client.FormatPortList(l.Ports)
			block += " ports " + ps + " \n"
		}
		block += "!\n"
	}
	out := strings.Join(kept, "")
	if block == "" {
		return out
	}
	if i := strings.Index(out, "\nvlan "); i >= 0 {
		return out[:i+1] + block + out[i+1:]
	}
	return addRootLine(out, strings.TrimSuffix(block, "\n"))
}

// emuSTP applies a spanning-tree line to the other lines of a VLAN
// block, as recorded on icx00: "no spanning-tree" and "spanning-tree"
// switch it off and on, "[no] spanning-tree 802-1w" switches protocol,
// and both reset the priorities; priorities replace their own line.
func emuSTP(other []string, line string) []string {
	isSTP := func(l string) bool { return strings.HasPrefix(l, "spanning-tree") || l == "no spanning-tree" }
	notSTP := slices.DeleteFunc(slices.Clone(other), isSTP)
	switch line {
	case "no spanning-tree":
		return append(notSTP, "no spanning-tree")
	case "spanning-tree", "no spanning-tree 802-1w":
		return notSTP
	case "spanning-tree 802-1w":
		return append(notSTP, "spanning-tree 802-1w")
	}
	key := line
	if i := strings.Index(line, " priority "); i >= 0 {
		key = line[:i]
	}
	remove := strings.HasPrefix(key, "no ")
	key = strings.TrimPrefix(key, "no ")
	kept := slices.DeleteFunc(slices.Clone(other), func(l string) bool { return strings.HasPrefix(l, key+" priority ") })
	if remove {
		return kept
	}
	return append(kept, line)
}

// emuDropRoot removes the root lines that start with prefix.
func emuDropRoot(rc, prefix string) string {
	var kept []string
	for _, l := range strings.SplitAfter(rc, "\n") {
		if !strings.HasPrefix(l, prefix) {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, "")
}

// emuNTPServer adds or removes a "server" line of the ntp block.
func emuNTPServer(rc, line string) string {
	if addr, ok := strings.CutPrefix(line, "no server "); ok {
		return strings.Replace(rc, "\n server "+addr+"\n", "\n", 1)
	}
	return strings.Replace(rc, "\nntp\n", "\nntp\n "+line+"\n", 1)
}

// emuCommunities are the SNMP communities of the emulated switch, as
// "NAME ro|rw". Tests using them must not run in parallel.
var emuCommunities = map[string]bool{}
