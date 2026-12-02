package client

import (
	"reflect"
	"testing"
)

// Recorded on icx00's console (2026-12-02), static and dynamic.
const lagConfig = "lag tfprobe static id 10\r\n ports ethe 1/1/9 to 1/1/10 \r\n!\r\nlag tfprobe2 dynamic id 11\r\n ports ethe 1/1/7 to 1/1/8 \r\n!\r\nlag empty static id 12\r\n!\r\n" +
	"vlan 10 name LAN by port\r\n tagged ethe 1/1/1 to 1/1/3 ethe 1/1/12 ethe 1/3/1 to 1/3/2 \r\n untagged ethe 1/1/4 to 1/1/6 lag 10 to 11 \r\n!\r\nend\r\n"

func TestParseRunningConfigLAGs(t *testing.T) {
	got, err := ParseRunningConfigLAGs(lagConfig)
	want := map[string]LAGConfig{
		"tfprobe":  {Name: "tfprobe", Type: "static", ID: 10, Ports: []string{"1/1/9", "1/1/10"}},
		"tfprobe2": {Name: "tfprobe2", Type: "dynamic", ID: 11, Ports: []string{"1/1/7", "1/1/8"}},
		"empty":    {Name: "empty", Type: "static", ID: 12, Ports: []string{}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, err := ParseRunningConfigLAGs(fixtureConfig(t)); err != nil || len(got) != 0 {
		t.Fatalf("icx00 = %+v, %v", got, err)
	}
	vlans, err := ParseRunningConfigVLANs(lagConfig)
	if err != nil || !reflect.DeepEqual(vlans[10].UntaggedLAGs, []int{10, 11}) || !reflect.DeepEqual(vlans[10].Untagged, []string{"1/1/4", "1/1/5", "1/1/6"}) {
		t.Fatalf("vlan 10 = %+v, %v", vlans[10], err)
	}
}

func TestParseMemberList(t *testing.T) {
	ports, lags, err := ParseMemberList("ethe 1/1/4 to 1/1/8 ethe 1/1/11 lag 10")
	if err != nil || !reflect.DeepEqual(ports, []string{"1/1/4", "1/1/5", "1/1/6", "1/1/7", "1/1/8", "1/1/11"}) || !reflect.DeepEqual(lags, []int{10}) {
		t.Fatalf("got %v %v %v", ports, lags, err)
	}
	if ports, lags, err := ParseMemberList("lag 3 lag 1 to 2"); err != nil || ports != nil || !reflect.DeepEqual(lags, []int{1, 2, 3}) {
		t.Fatalf("got %v %v %v", ports, lags, err)
	}
	for _, bad := range []string{"lag", "lag x", "lag 3 to", "lag 3 to 1", ""} {
		if _, _, err := ParseMemberList(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestBuildLAGConfig(t *testing.T) {
	d := LAGConfig{Name: "up", Type: "dynamic", ID: 5, Ports: []string{"1/1/9", "1/1/10"}}
	out, removed, err := BuildLAGConfig(nil, d)
	if err != nil || out != "lag up dynamic id 5\nports ethe 1/1/9 to 1/1/10\nexit" || removed != nil {
		t.Fatalf("create: %q %v %v", out, removed, err)
	}
	cur := d
	d.Ports = []string{"1/1/10", "1/1/11"}
	out, removed, err = BuildLAGConfig(&cur, d)
	if err != nil || out != "lag up\nno ports ethe 1/1/9\nports ethe 1/1/11\nexit" || !reflect.DeepEqual(removed, []string{"1/1/9"}) {
		t.Fatalf("update: %q %v %v", out, removed, err)
	}
	if out, _, _ := BuildLAGConfig(&cur, cur); out != "" {
		t.Fatalf("same: %q", out)
	}
	out, err = BuildLAGDelete(cur)
	if err != nil || out != "lag up\nno ports ethe 1/1/9 to 1/1/10\nexit\nno lag up dynamic id 5" {
		t.Fatalf("delete: %q %v", out, err)
	}
	if out, _ := BuildLAGDelete(LAGConfig{Name: "e", Type: "static", ID: 2}); out != "no lag e static id 2" {
		t.Fatalf("delete empty: %q", out)
	}
}

func TestBuildVLANConfigLAGs(t *testing.T) {
	cur := VLANConfig{ID: 10, Name: "LAN", UntaggedLAGs: []int{10}}
	others := map[int]VLANConfig{10: cur, 20: {ID: 20, UntaggedLAGs: []int{11}}}
	out, err := BuildVLANConfig(&cur, VLANConfig{ID: 10, Name: "LAN", TaggedLAGs: []int{12}, UntaggedLAGs: []int{11}}, others)
	want := "vlan 20\nno untagged lag 11\nexit\nvlan 10\nno untagged lag 10\ntagged lag 12\nuntagged lag 11\nexit"
	if err != nil || out != want {
		t.Fatalf("got %q, %v; want %q", out, err, want)
	}
}
