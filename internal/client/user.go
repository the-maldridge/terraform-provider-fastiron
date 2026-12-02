package client

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// User is a local user account, as "show users" lists it. The running
// config masks the hash ("username super password ....."), so users are
// read from "show users".
type User struct {
	Name string
	// PasswordHash is the MD5-crypt hash ("$1$salt$hash").
	PasswordHash string
	// Privilege is 0 (read-write), 4 (port-config), 5 (read-only),
	// 6 (cloud-user) or 7 (no-syslog-read), as "username X privilege ?"
	// lists them on icx00.
	Privilege int
}

// Privileges are the privilege levels icx00 offers.
var Privileges = []int{0, 4, 5, 6, 7}

// PasswordHashRe is an MD5-crypt hash as the switch takes it with
// "password 8" and prints it in "show users".
var PasswordHashRe = regexp.MustCompile(`^\$1\$[./0-9A-Za-z]{1,8}\$[./0-9A-Za-z]{22}$`)

// UserNameRe is a user name as the provider accepts it. The switch takes
// any ASCII string; the provider keeps to characters that need no
// quoting, and 1 to 31 of them (a conservative limit, not measured).
var UserNameRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,31}$`)

func usersHalfRead(line string) error {
	return fmt.Errorf("fastiron: cannot parse show users line %q", line)
}

// ParseShowUsers reads the users of a "show users" output, keyed by
// name. Columns are found from the header, since a user without a
// password would leave a gap in the row.
func ParseShowUsers(output string) (map[string]User, error) {
	users := make(map[string]User)
	var pw, enc, priv, status int
	header := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.TrimSpace(line) == "", strings.HasPrefix(line, "===="):
			continue
		case strings.HasPrefix(line, "Username "):
			pw, enc = strings.Index(line, "Password"), strings.Index(line, "Encrypt")
			priv, status = strings.Index(line, "Priv"), strings.Index(line, "Status")
			if pw < 0 || enc < pw || priv < enc || status < priv {
				return nil, usersHalfRead(line)
			}
			header = true
			continue
		case !header:
			continue
		}
		if len(line) <= status {
			return nil, usersHalfRead(line)
		}
		name := strings.TrimSpace(line[:pw])
		hash := strings.TrimSpace(line[pw:enc])
		p, err := strconv.Atoi(strings.TrimSpace(line[priv:status]))
		if err != nil || name == "" || (hash != "" && !PasswordHashRe.MatchString(hash)) {
			return nil, usersHalfRead(line)
		}
		users[name] = User{Name: name, PasswordHash: hash, Privilege: p}
	}
	if !header {
		return nil, fmt.Errorf("fastiron: show users output has no header")
	}
	return users, nil
}

// BuildUserConfig returns the line that creates the user or sets its
// password and privilege.
func BuildUserConfig(u User) string {
	return fmt.Sprintf("username %s privilege %d password 8 %s", u.Name, u.Privilege, u.PasswordHash)
}

// BuildUserDeleteConfig returns the line that removes the user.
func BuildUserDeleteConfig(name string) string {
	return "no username " + name
}
