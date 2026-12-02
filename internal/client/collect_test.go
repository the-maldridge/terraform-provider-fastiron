package client

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-maldridge/bowden/transcript"
)

// fixtureDir is icx00, an ICX7150-C12-POE on 08.0.95rT211, recorded by
// cmd/collect with the domain name replaced by example.net.
const fixtureDir = "../../fixtures/fastiron_icx00/"

// TestFixtureReplay replays the whole recording through Collect, the
// sequence cmd/collect ran to make it, under every chunking, and checks
// what it captured and that the recording is used up. A write the
// recording does not have next fails the replay at once with an error
// naming the section.
func TestFixtureReplay(t *testing.T) {
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) { testFixtureReplay(t, fixtureDir, "SSH@icx00", ch.c) })
	}
}

// consoleFixtureDir is the same switch recorded by cmd/collect over its
// serial console (9600 8N1), from a console left at "Please Enter Login
// Name:", with the domain name and the password hash in "show users"
// replaced. The console prints one character per read, so this replay
// also covers prompts and failures that arrive in pieces.
const consoleFixtureDir = "../../fixtures/fastiron_icx00_console/"

func TestConsoleFixtureReplay(t *testing.T) {
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) { testFixtureReplay(t, consoleFixtureDir, "icx00", ch.c) })
	}
}

func testFixtureReplay(t *testing.T, dir, prompt string, c transcript.Chunking) {
	cl, err := NewFromFixture(dir+"session.transcript", c)
	if err != nil {
		t.Fatalf("NewFromFixture: %v", err)
	}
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

	want := map[string][]string{
		"show_version.txt":             {"08.0.95rT211", "ICX7150-C12-POE"},
		"prompts.log":                  {`privileged_exec: "` + prompt + `#"`, `configuration: "` + prompt + `(config)#"`},
		"errors.log":                   {"Invalid input -> badcommand123", "Incomplete command.", "Error - Invalid vlan 99999"},
		"running_config.cfg":           {"hostname icx00", "vlan 10 name LAN by port"},
		"shows/show_vlan.txt":          {"PORT-VLAN 10, Name LAN"},
		"shows/show_interfaces.txt":    {"Port       Link"},
		"shows/show_users.txt":         {"super"},
		"shows/show_configuration.txt": {"Startup configuration:"},
	}
	for file, subs := range want {
		for _, sub := range subs {
			if !strings.Contains(got.Files[file], sub) {
				t.Errorf("%s does not contain %q", file, sub)
			}
		}
	}
}
