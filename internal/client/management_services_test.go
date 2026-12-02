package client

import "testing"

func TestParseRunningConfigManagementServices(t *testing.T) {
	got, _ := ParseRunningConfigManagementServices(fixtureConfig(t))
	if want := (ManagementServices{HTTP: true}); got != want {
		t.Fatalf("icx00 = %+v, want %+v", got, want)
	}
	if got, _ := ParseRunningConfigManagementServices("end\n"); got != DefaultManagementServices {
		t.Fatalf("empty = %+v, want the defaults", got)
	}
	got, _ = ParseRunningConfigManagementServices("no web-management http\r\nweb-management https \r\nend\r\n")
	if want := (ManagementServices{Telnet: true, HTTPS: true}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestBuildManagementServicesConfig(t *testing.T) {
	icx00 := ManagementServices{HTTP: true}
	tests := []struct {
		want ManagementServices
		out  string
	}{
		{icx00, ""},
		{ManagementServices{HTTPS: true}, "no web-management http\nweb-management https"},
		{ManagementServices{Telnet: true, HTTP: true}, "telnet server"},
	}
	for _, tc := range tests {
		if got := BuildManagementServicesConfig(icx00, tc.want); got != tc.out {
			t.Errorf("%+v: got %q, want %q", tc.want, got, tc.out)
		}
	}
}
