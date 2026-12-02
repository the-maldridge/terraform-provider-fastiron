package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigAAA(t *testing.T) {
	got, err := ParseRunningConfigAAA(fixtureConfig(t))
	want := AAAConfig{Login: []string{"local"}, WebServer: []string{"local"}, EnableConsole: true}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("icx00 = %+v, %v; want %+v", got, err, want)
	}
	got, err = ParseRunningConfigAAA("aaa authentication login default radius local \r\naaa authentication login privilege-mode\r\naaa authentication enable default local\r\naaa accounting exec default start-stop radius\r\nend\r\n")
	want = AAAConfig{Login: []string{"radius", "local"}, LoginPrivilegeMode: true}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
	if got, err := ParseRunningConfigAAA("end\n"); err != nil || !reflect.DeepEqual(got, AAAConfig{}) {
		t.Fatalf("empty = %+v, %v", got, err)
	}
}

func TestBuildAAAConfig(t *testing.T) {
	icx00 := AAAConfig{Login: []string{"local"}, WebServer: []string{"local"}, EnableConsole: true}
	tests := map[string]struct {
		cur, want AAAConfig
		out       string
	}{
		"same":    {icx00, icx00, ""},
		"replace": {icx00, AAAConfig{Login: []string{"radius", "local"}, WebServer: []string{"local"}, EnableConsole: true}, "aaa authentication login default radius local"},
		"remove":  {icx00, AAAConfig{Login: []string{"local"}, EnableConsole: true}, "no aaa authentication web-server default local"},
		"flags":   {icx00, AAAConfig{Login: []string{"local"}, WebServer: []string{"local"}, LoginPrivilegeMode: true}, "aaa authentication login privilege-mode\nno enable aaa console"},
		"all off": {icx00, AAAConfig{}, "no aaa authentication login default local\nno aaa authentication web-server default local\nno enable aaa console"},
	}
	for name, tc := range tests {
		if got := BuildAAAConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%s: got %q, want %q", name, got, tc.out)
		}
	}
}
