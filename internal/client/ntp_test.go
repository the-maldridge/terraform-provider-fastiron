package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigNTP(t *testing.T) {
	// The forms recorded on icx00's console.
	got, err := ParseRunningConfigNTP("clock summer-time\r\nclock timezone us Pacific\r\nntp\r\n server 172.16.34.1\r\n server time.example.org key 1\r\n!\r\nend\r\n")
	if err != nil {
		t.Fatal(err)
	}
	want := NTPConfig{Timezone: "us pacific", SummerTime: true, Servers: []string{"172.16.34.1", "time.example.org"}, Block: true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	for line, tz := range map[string]string{"clock timezone europe CET": "europe cet", "clock timezone gmt GMT-08": "gmt gmt-08"} {
		if got, err := ParseRunningConfigNTP(line + "\r\nend\r\n"); err != nil || got.Timezone != tz {
			t.Errorf("%s: %+v, %v", line, got, err)
		}
	}
	if got, err := ParseRunningConfigNTP("ntp\r\n authenticate\r\n!\r\nend\r\n"); err != nil || !got.Other || got.Servers != nil {
		t.Errorf("other: %+v, %v", got, err)
	}
	if got, err := ParseRunningConfigNTP(fixtureConfig(t)); err != nil || !reflect.DeepEqual(got, NTPConfig{Timezone: DefaultTimezone}) {
		t.Errorf("icx00: %+v, %v", got, err)
	}
}

func TestBuildNTPConfig(t *testing.T) {
	def := NTPConfig{Timezone: DefaultTimezone}
	tests := map[string]struct {
		cur, want NTPConfig
		out       string
	}{
		"same": {def, def, ""},
		"all": {def, NTPConfig{Timezone: "us pacific", SummerTime: true, Servers: []string{"172.16.34.1"}},
			"clock timezone us pacific\nclock summer-time\nntp\nserver 172.16.34.1\nexit"},
		"swap server": {NTPConfig{Timezone: "us pacific", Servers: []string{"a", "b"}, Block: true}, NTPConfig{Timezone: "us pacific", Servers: []string{"b", "c"}},
			"ntp\nno server a\nserver c\nexit"},
		"back to default": {NTPConfig{Timezone: "us pacific", SummerTime: true, Servers: []string{"a"}, Block: true}, def,
			"clock timezone gmt gmt+00\nno clock summer-time\nntp\nno server a\nexit\nno ntp"},
		"empty block":      {NTPConfig{Timezone: DefaultTimezone, Block: true}, def, "no ntp"},
		"keep other lines": {NTPConfig{Timezone: DefaultTimezone, Servers: []string{"a"}, Block: true, Other: true}, def, "ntp\nno server a\nexit"},
	}
	for name, tc := range tests {
		if got := BuildNTPConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%s: got %q, want %q", name, got, tc.out)
		}
	}
}

func TestValidateTimezone(t *testing.T) {
	for _, ok := range []string{"us pacific", "europe cet", "gmt gmt-08:30", "australia est"} {
		if err := ValidateTimezone(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"us Pacific", "pacific", "us  pacific", "mars utc", "gmt gmt+13"} {
		if ValidateTimezone(bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
