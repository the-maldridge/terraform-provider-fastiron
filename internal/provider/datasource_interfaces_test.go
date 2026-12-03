package provider

import (
	"context"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func (ts *testServer) readDataSource(typ string) map[string]tftypes.Value {
	ts.t.Helper()
	s, ok := ts.schemas.DataSourceSchemas[typ]
	if !ok {
		ts.t.Fatalf("unknown data source %s", typ)
	}
	ot := s.ValueType()
	resp, err := ts.server.ReadDataSource(context.Background(), &tfprotov6.ReadDataSourceRequest{TypeName: typ, Config: ts.object(ot, nil)})
	if err != nil {
		ts.t.Fatal(err)
	}
	failOnDiags(ts.t, "ReadDataSource "+typ, resp.Diagnostics)
	return ts.attrs(ot, resp.State)
}

func TestInterfacesDataSource(t *testing.T) {
	brief, err := os.ReadFile("../../fixtures/fastiron_icx00/shows/show_interfaces.txt")
	if err != nil {
		t.Fatal(err)
	}
	f := fixtureSwitch(t)
	rc := f.shows["show running-config"]
	i := strings.Index(rc, "interface ethernet 1/3/1")
	// A LAG and a named, disabled port, in the forms recorded on icx00.
	f.shows["show running-config"] = rc[:i] + "lag uplink static id 10\r\n ports ethe 1/1/10 ethe 1/1/9 \r\n!\r\n" +
		"interface ethernet 1/1/2\r\n port-name desk phone\r\n disable\r\n!\r\n" + rc[i:]
	f.shows["show interfaces brief"] = string(brief)
	ts := newTestServer(t, f)
	got := ts.readDataSource("fastiron_interfaces")

	var ports, lags []tftypes.Value
	if err := got["ports"].As(&ports); err != nil {
		t.Fatal(err)
	}
	if err := got["lags"].As(&lags); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 16 || len(lags) != 1 {
		t.Fatalf("%d ports, %d lags", len(ports), len(lags))
	}
	port := func(i int) map[string]tftypes.Value {
		var m map[string]tftypes.Value
		if err := ports[i].As(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	num := func(v tftypes.Value) int64 {
		if v.IsNull() {
			return -1
		}
		var n big.Float
		if err := v.As(&n); err != nil {
			t.Fatal(err)
		}
		i, _ := n.Int64()
		return i
	}
	p2 := port(1)
	if asString(t, p2["port"]) != "1/1/2" || asString(t, p2["name"]) != "desk phone" || asBool(t, p2["enabled"]) || num(p2["lag_id"]) != -1 {
		t.Errorf("1/1/2 = %v", p2)
	}
	p9 := port(8)
	if asString(t, p9["port"]) != "1/1/9" || num(p9["lag_id"]) != 10 || num(p9["pvid"]) != 10 || !p9["speed"].IsNull() || asBool(t, p9["up"]) {
		t.Errorf("1/1/9 = %v", p9)
	}
	up := port(14)
	if asString(t, up["port"]) != "1/3/1" || !asBool(t, up["up"]) || asString(t, up["speed"]) != "10G" || !asBool(t, up["tagged"]) || asString(t, up["mac"]) != "d4c1.9e8c.10a3" {
		t.Errorf("1/3/1 = %v", up)
	}
	var lag map[string]tftypes.Value
	if err := lags[0].As(&lag); err != nil {
		t.Fatal(err)
	}
	if asString(t, lag["name"]) != "uplink" || num(lag["lag_id"]) != 10 || strings.Join(asStrings(t, lag["ports"]), ",") != "1/1/9,1/1/10" {
		t.Errorf("lag = %v", lag)
	}
	if n := f.count("show running-config"); n != 1 {
		t.Errorf("show running-config ran %d times", n)
	}
}
