package client

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-maldridge/bowden/transcript"
)

// probeEvents is what Prompt records: a bare return and the prompt.
func probeEvents(prompt string) []transcript.Event {
	return []transcript.Event{w("\n"), r("\r\n" + prompt + " ")}
}

// syntheticCollection is a hand-written session for Collect, in the
// order Collect runs: SYNTHETIC, see client_test.go. A recording of a
// real switch replaces it, and then this test goes.
func syntheticCollection() []transcript.Event {
	const (
		priv = "icx00#"
		conf = "icx00(config)#"
	)
	var ev []transcript.Event
	add := func(e ...transcript.Event) { ev = append(ev, e...) }
	probes := func(n int, p string) {
		for i := 0; i < n; i++ {
			add(probeEvents(p)...)
		}
	}
	add(loginPrivileged()...)
	// version
	add(cmd("show version", "  Version 08.0.95rT211\r\n", priv)...)
	// modes
	probes(2, priv)
	add(cmd("configure terminal", "", conf)...)
	probes(2, conf)
	add(cmd("end", "", priv)...)
	// config_sessions
	probes(1, priv)
	add(cmd("configure terminal", "", conf)...)
	add(cmd("vlan 1", "", "icx00(config-vlan-1)#")...)
	add(cmd("exit", "", conf)...)
	add(cmd("interface ethernet 1/1/1", "", "icx00(config-if-e1000-1/1/1)#")...)
	add(cmd("exit", "", conf)...)
	probes(1, conf)
	add(cmd("end", "", priv)...)
	// error_strings
	add(cmd("show badcommand123", "Invalid input -> badcommand123\r\n", priv)...)
	add(cmd("show", "Incomplete command.\r\n", priv)...)
	add(cmd("show interfaces ethernet 9/9/9", "Invalid input -> 9/9/9\r\n", priv)...)
	probes(1, priv)
	add(cmd("configure terminal", "", conf)...)
	add(cmd("badcommand123", "Invalid input -> badcommand123\r\n", conf)...)
	add(cmd("vlan 99999", "Error - invalid VLAN ID\r\n", conf)...)
	add(cmd("interface ethernet 9/9/9", "Invalid input -> 9/9/9\r\n", conf)...)
	probes(1, conf)
	add(cmd("end", "", priv)...)
	// running_config, shows
	add(cmd("show running-config", "ver 08.0.95rT211\r\n!\r\nhostname icx00\r\nend\r\n", priv)...)
	for _, s := range collectShows(CollectOptions{VLAN: "1", Interface: "1/1/1"}) {
		add(cmd(s[1], "output of "+s[1]+"\r\n", priv)...)
	}
	add(logout()...)
	return ev
}

func TestCollectSynthetic(t *testing.T) {
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) {
			cl := newReplay(&transcript.Transcript{Events: syntheticCollection()}, ch.c, t.Name())
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := cl.Open(ctx); err != nil {
				t.Fatalf("Open: %v", err)
			}
			got := Collect(ctx, cl, CollectOptions{})
			for _, err := range got.Errors {
				t.Error(err)
			}
			if err := cl.Close(ctx); err != nil {
				t.Fatalf("Close: %v", err)
			}
			used(t, cl)
			for file, want := range map[string]string{
				"show_version.txt":    "08.0.95rT211",
				"running_config.cfg":  "hostname icx00",
				"errors.log":          "Incomplete command.",
				"prompts.log":         `configuration: "icx00(config)#"`,
				"shows/show_vlan.txt": "output of show vlan",
			} {
				if !strings.Contains(got.Files[file], want) {
					t.Errorf("%s = %q, want it to contain %q", file, got.Files[file], want)
				}
			}
		})
	}
}
