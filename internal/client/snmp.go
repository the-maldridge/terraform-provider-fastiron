package client

import (
	"regexp"
	"strings"
)

// SNMP access levels of "snmp-server community NAME ro|rw".
var SNMPAccess = []string{"ro", "rw"}

// SNMPCommunityRe is a community string the provider accepts: the CLI
// takes an "ASCII string"; spaces, quotes and "?" would not survive
// the CLI, and 32 characters is kept to as FastIron's documented limit.
var SNMPCommunityRe = regexp.MustCompile(`^[A-Za-z0-9_.@#%+=:,/-]{1,32}$`)

// ParseRunningConfigSNMPCommunities counts the "snmp-server community"
// lines by access. As recorded on icx00, the switch prints every
// community masked ("snmp-server community ..... ro"), so which
// communities exist cannot be read, only how many of each access.
func ParseRunningConfigSNMPCommunities(output string) (map[string]int, error) {
	counts := map[string]int{}
	for _, line := range rootLines(output) {
		rest, ok := strings.CutPrefix(line, "snmp-server community ")
		if !ok {
			if strings.HasPrefix("snmp-server community", line) && strings.HasPrefix(line, "snmp-server c") {
				return nil, halfRead(line)
			}
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 2 || (f[1] != "ro" && f[1] != "rw") {
			return nil, halfRead(line)
		}
		counts[f[1]]++
	}
	return counts, nil
}

// BuildSNMPCommunity returns the line that adds the community with the
// access; BuildSNMPCommunityDelete the one that removes it. The same
// string with ro and rw is two lines, each removed on its own.
func BuildSNMPCommunity(community, access string) string {
	return "snmp-server community " + community + " " + access
}

func BuildSNMPCommunityDelete(community, access string) string {
	return "no " + BuildSNMPCommunity(community, access)
}
