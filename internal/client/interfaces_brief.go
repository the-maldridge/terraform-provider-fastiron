package client

import (
	"fmt"
	"strconv"
	"strings"
)

// PortStatus is a data port's row of "show interfaces brief", as icx00
// prints it:
//
//	Port       Link    State   Dupl Speed Trunk Tag Pvid Pri MAC             Name
//	1/3/1      Up      Forward Full 10G   None  Yes 1    0   d4c1.9e8c.10a3
//
// "None" is kept as "" (PVID as 0). The name column is left out: it is
// cut short, and the running config has it whole.
type PortStatus struct {
	Port     string
	Link     string // Up, Down, Disable, ...
	STPState string // Forward, Blocking, None, ...
	Duplex   string
	Speed    string
	Tagged   bool
	PVID     int
	MAC      string
}

// ParseShowInterfacesBrief returns the data ports of "show interfaces
// brief" in the order printed. Rows that are not data ports (mgmt1)
// are skipped; a data port row that cannot be read is a half read.
func ParseShowInterfacesBrief(output string) ([]PortStatus, error) {
	var out []PortStatus
	header := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		f := strings.Fields(line)
		switch {
		case len(f) == 0, strings.HasPrefix(line, "===="):
			continue
		case f[0] == "Port" && len(f) > 1 && f[1] == "Link":
			header = true
			continue
		case !header:
			continue
		}
		port, err := ParsePortRef(f[0])
		if err != nil {
			continue
		}
		if port != f[0] || len(f) < 10 {
			return nil, fmt.Errorf("fastiron: show interfaces brief: half-read row %q", line)
		}
		none := func(s string) string {
			if s == "None" {
				return ""
			}
			return s
		}
		s := PortStatus{Port: port, Link: f[1], STPState: f[2], Duplex: none(f[3]), Speed: none(f[4]), MAC: f[9]}
		switch f[6] {
		case "Yes":
			s.Tagged = true
		case "No":
		default:
			return nil, fmt.Errorf("fastiron: show interfaces brief: half-read row %q", line)
		}
		if f[7] != "None" {
			if s.PVID, err = strconv.Atoi(f[7]); err != nil {
				return nil, fmt.Errorf("fastiron: show interfaces brief: half-read row %q", line)
			}
		}
		if len(s.MAC) != len("d4c1.9e8c.10a3") {
			return nil, fmt.Errorf("fastiron: show interfaces brief: half-read row %q", line)
		}
		out = append(out, s)
	}
	if !header {
		return nil, fmt.Errorf("fastiron: show interfaces brief output has no header")
	}
	return out, nil
}
