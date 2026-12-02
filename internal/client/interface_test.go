package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigInterfacesFixture(t *testing.T) {
	got, err := ParseRunningConfigInterfaces(fixtureConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]InterfaceConfig{"1/3/1": {Port: "1/3/1", DHCPSnoopingTrust: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseRunningConfigInterfacesForms(t *testing.T) {
	cfg := "interface management 1\n disable\n!\n" +
		"interface ethernet 1/1/4\n port-name Uplink to core \n disable\n speed-duplex 1000-full\n!\n" +
		"interface ethernet 01/1/5\r\n dhcp snooping trust\r\n!\r\n" +
		"interface ethernet 1/1/6\n!\n" +
		"interface ve 10\n port-name x\n!\nend\n"
	got, err := ParseRunningConfigInterfaces(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]InterfaceConfig{
		"1/1/4": {Port: "1/1/4", Name: "Uplink to core", Disabled: true, Speed: "1000-full"},
		"1/1/5": {Port: "1/1/5", DHCPSnoopingTrust: true},
		"1/1/6": {Port: "1/1/6"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseRunningConfigInterfacesRange(t *testing.T) {
	if _, err := ParseRunningConfigInterfaces("interface ethernet 1/1/1 to 1/1/4\n disable\nend\n"); err == nil {
		t.Fatal("a range block must be an error, not skipped")
	}
}

func TestBuildInterfaceConfig(t *testing.T) {
	p := "1/1/4"
	tests := map[string]struct {
		cur, want InterfaceConfig
		out       string
	}{
		"same":        {InterfaceConfig{Port: p}, InterfaceConfig{Port: p}, ""},
		"name":        {InterfaceConfig{Port: p}, InterfaceConfig{Port: p, Name: "Uplink to core"}, "interface ethernet 1/1/4\nport-name Uplink to core\nexit"},
		"remove name": {InterfaceConfig{Port: p, Name: "x"}, InterfaceConfig{Port: p}, "interface ethernet 1/1/4\nno port-name\nexit"},
		"disable":     {InterfaceConfig{Port: p}, InterfaceConfig{Port: p, Disabled: true}, "interface ethernet 1/1/4\ndisable\nexit"},
		"enable":      {InterfaceConfig{Port: p, Disabled: true}, InterfaceConfig{Port: p}, "interface ethernet 1/1/4\nenable\nexit"},
		"trust":       {InterfaceConfig{Port: p}, InterfaceConfig{Port: p, DHCPSnoopingTrust: true}, "interface ethernet 1/1/4\ndhcp snooping trust\nexit"},
		"untrust":     {InterfaceConfig{Port: p, DHCPSnoopingTrust: true}, InterfaceConfig{Port: p}, "interface ethernet 1/1/4\nno dhcp snooping trust\nexit"},
		"speed":       {InterfaceConfig{Port: p}, InterfaceConfig{Port: p, Speed: "1000-full"}, "interface ethernet 1/1/4\nspeed-duplex 1000-full\nexit"},
		"respeed":     {InterfaceConfig{Port: p, Speed: "100-full"}, InterfaceConfig{Port: p, Speed: "1000-full"}, "interface ethernet 1/1/4\nspeed-duplex 1000-full\nexit"},
		"unspeed":     {InterfaceConfig{Port: p, Speed: "1000-full"}, InterfaceConfig{Port: p}, "interface ethernet 1/1/4\nno speed-duplex 1000-full\nexit"},
		"all": {
			InterfaceConfig{Port: p},
			InterfaceConfig{Port: p, Name: "x", Disabled: true, DHCPSnoopingTrust: true},
			"interface ethernet 1/1/4\nport-name x\ndisable\ndhcp snooping trust\nexit",
		},
	}
	for name, tc := range tests {
		if got := BuildInterfaceConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%s: got %q, want %q", name, got, tc.out)
		}
	}
}
