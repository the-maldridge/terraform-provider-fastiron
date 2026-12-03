package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigSNMPCommunities(t *testing.T) {
	// The masked forms recorded on icx00's console.
	got, err := ParseRunningConfigSNMPCommunities("hostname icx00\r\nsnmp-server community ..... ro\r\nsnmp-server community ..... rw\r\nsnmp-server community ..... ro view x\r\nend\r\n")
	if err != nil || !reflect.DeepEqual(got, map[string]int{"ro": 2, "rw": 1}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := ParseRunningConfigSNMPCommunities(fixtureConfig(t)); err != nil || len(got) != 0 {
		t.Fatalf("icx00: %v, %v", got, err)
	}
	if got := BuildSNMPCommunityDelete("public", "ro"); got != "no snmp-server community public ro" {
		t.Fatal(got)
	}
	for s, ok := range map[string]bool{"public": true, "a-b_c.d": true, "has space": false, "": false, "what?": false, `q"`: false, "123456789012345678901234567890123": false} {
		if SNMPCommunityRe.MatchString(s) != ok {
			t.Errorf("%q: want %v", s, ok)
		}
	}
}
