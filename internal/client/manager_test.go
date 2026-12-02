package client

import (
	"reflect"
	"testing"
)

func TestParseRunningConfigManager(t *testing.T) {
	got, err := ParseRunningConfigManager(fixtureConfig(t))
	want := ManagerConfig{Registrar: true, PortList: []int{987}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("icx00 = %v, %v; want %v", got, err, want)
	}
	got, err = ParseRunningConfigManager("manager disable\r\nmanager registrar sw-registrar.example.net \r\nmanager port-list 987 4443\r\nmanager active-list 10.0.0.1\r\nend\r\n")
	want = ManagerConfig{Disabled: true, Registrar: true, RegistrarHost: "sw-registrar.example.net", PortList: []int{987, 4443}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
	if got, err := ParseRunningConfigManager("end\n"); err != nil || !reflect.DeepEqual(got, ManagerConfig{}) {
		t.Fatalf("empty = %v, %v", got, err)
	}
}

func TestBuildManagerConfig(t *testing.T) {
	icx00 := ManagerConfig{Registrar: true, PortList: []int{987}}
	tests := map[string]struct {
		cur, want ManagerConfig
		out       string
	}{
		"same":                 {icx00, icx00, ""},
		"disable":              {icx00, ManagerConfig{Disabled: true, Registrar: true, PortList: []int{987}}, "manager disable"},
		"enable":               {ManagerConfig{Disabled: true}, ManagerConfig{}, "no manager disable"},
		"registrar":            {icx00, ManagerConfig{PortList: []int{987}}, "no manager registrar"},
		"host":                 {icx00, ManagerConfig{Registrar: true, RegistrarHost: "r.example.net", PortList: []int{987}}, "manager registrar r.example.net"},
		"host default":         {ManagerConfig{Registrar: true, RegistrarHost: "r.example.net"}, ManagerConfig{Registrar: true}, "no manager registrar\nmanager registrar"},
		"ports":                {icx00, ManagerConfig{Registrar: true, PortList: []int{987, 4443}}, "manager disable\nno manager port-list 987\nmanager port-list 987 4443\nno manager disable"},
		"ports off":            {icx00, ManagerConfig{Registrar: true}, "manager disable\nno manager port-list 987\nno manager disable"},
		"ports while disabled": {ManagerConfig{Disabled: true}, ManagerConfig{Disabled: true, PortList: []int{443}}, "manager port-list 443"},
		"all off":              {icx00, ManagerConfig{Disabled: true}, "manager disable\nno manager registrar\nno manager port-list 987"},
	}
	for name, tc := range tests {
		if got := BuildManagerConfig(tc.cur, tc.want); got != tc.out {
			t.Errorf("%s: got %q, want %q", name, got, tc.out)
		}
	}
}
