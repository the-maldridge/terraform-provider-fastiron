package client

import (
	"os"
	"reflect"
	"testing"
)

func TestParseShowUsers(t *testing.T) {
	b, err := os.ReadFile("../../fixtures/fastiron_icx00/shows/show_users.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseShowUsers(string(b))
	want := map[string]User{"super": {Name: "super", PasswordHash: scrubbedHash, Privilege: 0}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("icx00 = %+v, %v; want %+v", got, err, want)
	}
	// Two users, as icx00 printed them with a read-only one added.
	two := string(b) + "tfprobe                                         $1$abcdefgh$0123456789abcdefghijkl enabled   5    enabled  Never\r\n"
	got, err = ParseShowUsers(two)
	if err != nil || got["tfprobe"] != (User{Name: "tfprobe", PasswordHash: "$1$abcdefgh$0123456789abcdefghijkl", Privilege: 5}) {
		t.Fatalf("two = %+v, %v", got, err)
	}
	if _, err := ParseShowUsers("Invalid input -> users\r\n"); err == nil {
		t.Fatal("no header parsed without error")
	}
}

func TestBuildUserConfig(t *testing.T) {
	if got := BuildUserConfig(User{Name: "ops", PasswordHash: scrubbedHash, Privilege: 5}); got != "username ops privilege 5 password 8 "+scrubbedHash {
		t.Fatalf("got %q", got)
	}
	if got := BuildUserDeleteConfig("ops"); got != "no username ops" {
		t.Fatalf("got %q", got)
	}
}
