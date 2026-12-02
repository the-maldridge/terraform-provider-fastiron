package client

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// LAGTypes are the LAG types the provider manages. The switch also has
// "keep-alive", which is read but not managed.
var LAGTypes = []string{"static", "dynamic"}

// LAGNameRe is a LAG name as the provider accepts it. The switch takes
// "LAG name (1 - 64 characters)"; the provider keeps to characters that
// need no quoting.
var LAGNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// LAGConfig is a "lag NAME TYPE id N" block of the running config, as
// icx00 prints it:
//
//	lag tfprobe static id 10
//	 ports ethe 1/1/9 to 1/1/10
type LAGConfig struct {
	Name string
	Type string
	ID   int
	// Ports are the sorted canonical member ports; empty for a LAG with
	// none (not deployed).
	Ports []string
}

var lagHeaderRe = regexp.MustCompile(`^lag (\S+) (static|dynamic|keep-alive) id (\d+)$`)

// ParseRunningConfigLAGs parses the LAG blocks of a "show running-config"
// output, keyed by name. Lines of a block other than "ports" (LACP
// timeouts, per-port names) are skipped.
func ParseRunningConfigLAGs(output string) (map[string]LAGConfig, error) {
	lags := make(map[string]LAGConfig)
	var cur *LAGConfig
	flush := func() {
		if cur != nil {
			if cur.Ports == nil {
				cur.Ports = []string{}
			}
			lags[cur.Name] = *cur
			cur = nil
		}
	}
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			flush()
			if line != "lag" && !strings.HasPrefix(line, "lag ") {
				continue
			}
			m := lagHeaderRe.FindStringSubmatch(line)
			if m == nil {
				return nil, halfRead(line)
			}
			id, err := strconv.Atoi(m[3])
			if err != nil || id < 1 {
				return nil, halfRead(line)
			}
			cur = &LAGConfig{Name: m[1], Type: m[2], ID: id}
			continue
		}
		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "ports "):
			ports, err := ParsePortList(strings.TrimPrefix(trimmed, "ports "))
			if err != nil {
				return nil, fmt.Errorf("fastiron: lag %s: %q: %w", cur.Name, trimmed, err)
			}
			cur.Ports = unionPorts(cur.Ports, ports)
		case trimmed == "ports" || strings.HasPrefix("ports", trimmed):
			return nil, halfRead(line)
		}
	}
	flush()
	return lags, nil
}

// LAGByID returns the LAG with the given id.
func LAGByID(lags map[string]LAGConfig, id int) (LAGConfig, bool) {
	for _, l := range lags {
		if l.ID == id {
			return l, true
		}
	}
	return LAGConfig{}, false
}

// BuildLAGConfig returns the configuration that takes the LAG from
// current (nil if it does not exist) to desired, and the ports it takes
// out of the LAG, which the switch disables ("Success - Port 1/1/9 is
// disabled automatically to avoid potential loop"). Adding ports
// deploys the LAG; removing them all un-deploys it. Name, type and id
// must match current: changing them means a new LAG.
func BuildLAGConfig(current *LAGConfig, desired LAGConfig) (string, []string, error) {
	var curPorts []string
	if current != nil {
		curPorts = current.Ports
	}
	add, remove := PortDiff(curPorts, desired.Ports)
	if current != nil && len(add) == 0 && len(remove) == 0 {
		return "", nil, nil
	}
	header := "lag " + desired.Name
	if current == nil {
		header = fmt.Sprintf("lag %s %s id %d", desired.Name, desired.Type, desired.ID)
	}
	lines := []string{header}
	for _, step := range []struct {
		cmd   string
		ports []string
	}{{"no ports", remove}, {"ports", add}} {
		cmds, err := portCommands(step.cmd, step.ports)
		if err != nil {
			return "", nil, err
		}
		lines = append(lines, cmds...)
	}
	lines = append(lines, "exit")
	return strings.Join(lines, "\n"), remove, nil
}

// BuildLAGDelete returns the configuration that deletes the LAG: its
// ports first (the switch disables them), then the LAG.
func BuildLAGDelete(current LAGConfig) (string, error) {
	var lines []string
	if len(current.Ports) > 0 {
		cmds, err := portCommands("no ports", current.Ports)
		if err != nil {
			return "", err
		}
		lines = append(lines, "lag "+current.Name)
		lines = append(lines, cmds...)
		lines = append(lines, "exit")
	}
	lines = append(lines, fmt.Sprintf("no lag %s %s id %d", current.Name, current.Type, current.ID))
	return strings.Join(lines, "\n"), nil
}
