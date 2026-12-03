package client

import (
	"fmt"
	"slices"
	"strings"
)

// Timezones are the zones of "clock timezone <region> <zone>", by
// region, as icx00 lists them ("clock timezone ?"). The running config
// prints the zone in its own case ("clock timezone us Pacific", "europe
// CET", "gmt GMT-08"); they are kept here in the case the CLI takes.
var Timezones = map[string][]string{
	"us":        {"alaska", "aleutian", "arizona", "central", "east-indiana", "eastern", "hawaii", "michigan", "mountain", "pacific", "samoa"},
	"europe":    {"bst", "cest", "cet", "eest", "eet", "gmt", "ist", "msd", "msk", "west", "wet"},
	"australia": {"cst", "est", "wst"},
	"gmt": {
		"gmt+00", "gmt+01", "gmt+02", "gmt+03", "gmt+03:30", "gmt+04", "gmt+04:30", "gmt+05", "gmt+05:30", "gmt+06", "gmt+06:30",
		"gmt+07", "gmt+08", "gmt+09", "gmt+09:30", "gmt+10", "gmt+10:30", "gmt+11", "gmt+11:30", "gmt+12",
		"gmt-01", "gmt-02", "gmt-03", "gmt-03:30", "gmt-04", "gmt-05", "gmt-06", "gmt-07", "gmt-08", "gmt-08:30",
		"gmt-09", "gmt-09:30", "gmt-10", "gmt-11", "gmt-12",
	},
}

// DefaultTimezone is the zone a switch with no "clock timezone" line
// has; setting it removes the line.
const DefaultTimezone = "gmt gmt+00"

// TimezoneNames returns every "<region> <zone>", sorted.
func TimezoneNames() []string {
	var out []string
	for r, zs := range Timezones {
		for _, z := range zs {
			out = append(out, r+" "+z)
		}
	}
	slices.Sort(out)
	return out
}

// NTPConfig is the clock and NTP configuration the provider manages.
type NTPConfig struct {
	// Timezone is "<region> <zone>" in lower case.
	Timezone   string
	SummerTime bool
	// Servers are the addresses of the "server" lines of the ntp block,
	// in the order printed; options after the address are not kept.
	Servers []string
	// Block is whether there is an "ntp" block; Other whether it holds
	// lines other than servers (authentication, peers, ...).
	Block, Other bool
}

// ParseRunningConfigNTP reads the timezone, summer time and NTP
// servers of a "show running-config" output.
func ParseRunningConfigNTP(output string) (NTPConfig, error) {
	c := NTPConfig{Timezone: DefaultTimezone}
	in := false
	for _, line := range configLines(output) {
		if !strings.HasPrefix(line, " ") {
			in = line == "ntp"
			switch {
			case in:
				c.Block = true
			case line == "clock summer-time":
				c.SummerTime = true
			case strings.HasPrefix(line, "clock timezone "):
				f := strings.Fields(strings.ToLower(strings.TrimPrefix(line, "clock timezone ")))
				if len(f) != 2 || !slices.Contains(Timezones[f[0]], f[1]) {
					return NTPConfig{}, halfRead(line)
				}
				c.Timezone = f[0] + " " + f[1]
			case strings.HasPrefix("clock timezone", line) && strings.HasPrefix(line, "clock t"),
				strings.HasPrefix("clock summer-time", line) && strings.HasPrefix(line, "clock s"),
				line == "nt":
				return NTPConfig{}, halfRead(line)
			}
			continue
		}
		if !in {
			continue
		}
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "server "):
			f := strings.Fields(strings.TrimPrefix(t, "server "))
			c.Servers = append(c.Servers, f[0])
		case strings.HasPrefix("server", t):
			return NTPConfig{}, halfRead(line)
		default:
			c.Other = true
		}
	}
	return c, nil
}

// BuildNTPConfig returns the configuration that turns current into
// desired (Timezone, SummerTime, Servers), or "" when they agree. A
// block left with no servers and nothing else is removed ("no ntp"), as
// entering "ntp" leaves an empty block behind.
func BuildNTPConfig(current, desired NTPConfig) string {
	var lines []string
	if current.Timezone != desired.Timezone {
		lines = append(lines, "clock timezone "+desired.Timezone)
	}
	if current.SummerTime != desired.SummerTime {
		if desired.SummerTime {
			lines = append(lines, "clock summer-time")
		} else {
			lines = append(lines, "no clock summer-time")
		}
	}
	var block []string
	for _, s := range current.Servers {
		if !slices.Contains(desired.Servers, s) {
			block = append(block, "no server "+s)
		}
	}
	for _, s := range desired.Servers {
		if !slices.Contains(current.Servers, s) {
			block = append(block, "server "+s)
		}
	}
	if len(block) > 0 {
		lines = append(lines, "ntp")
		lines = append(lines, block...)
		lines = append(lines, "exit")
	}
	if current.Block && len(desired.Servers) == 0 && !current.Other {
		lines = append(lines, "no ntp")
	}
	return strings.Join(lines, "\n")
}

// ValidateTimezone checks a "<region> <zone>" name.
func ValidateTimezone(s string) error {
	f := strings.Fields(s)
	if len(f) != 2 || f[0]+" "+f[1] != s || !slices.Contains(Timezones[f[0]], f[1]) {
		return fmt.Errorf("%q is not a timezone such as \"us pacific\", \"europe cet\" or \"gmt gmt-08\"", s)
	}
	return nil
}
