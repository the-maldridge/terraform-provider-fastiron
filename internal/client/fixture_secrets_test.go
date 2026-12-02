package client

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// cryptHash is a crypt(3) hash such as FastIron's "$1$salt$hash".
var cryptHash = regexp.MustCompile(`\$[0-9a-z]{1,2}\$[./0-9A-Za-z]{1,16}\$[./0-9A-Za-z]{8,}`)

// scrubbedHash is the one hash a committed fixture may hold.
const scrubbedHash = "$1$scrubbed$0000000000000000000000"

// TestFixturesHoldNoHashes keeps real password hashes out of the
// committed recordings: they must be replaced with scrubbedHash.
func TestFixturesHoldNoHashes(t *testing.T) {
	err := filepath.WalkDir("../../fixtures", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, h := range cryptHash.FindAllString(string(b), -1) {
			if h != scrubbedHash {
				t.Errorf("%s holds a password hash (%.6s...); replace it with %s", path, h, scrubbedHash)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
