package client

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-maldridge/bowden/transcript"
)

// Every transcript in this file is SYNTHETIC: hand-written from the
// FastIron documentation, not recorded from a switch. They pin down what
// the platform does with the guesses in platform.go, and must be
// replaced by (or checked against) a real recording; see PLAN.md.

// chunkings are the ways a replay can deliver recorded output. A session
// must behave the same under all of them.
var chunkings = []struct {
	name string
	c    transcript.Chunking
}{
	{"as-recorded", transcript.AsRecorded},
	{"bytewise", transcript.Bytewise},
	{"coalesced", transcript.Coalesced},
}

// w and r build written and read events.
func w(s string) transcript.Event { return transcript.Event{Kind: transcript.Write, Data: []byte(s)} }
func r(s string) transcript.Event { return transcript.Event{Kind: transcript.Read, Data: []byte(s)} }

// secret is a redacted credential write.
func secret() transcript.Event { return transcript.Event{Kind: transcript.Write, Secret: true} }

// cmd is a command the switch echoes, answers with out, and ends with
// prompt.
func cmd(line, out, prompt string) []transcript.Event {
	return []transcript.Event{w(line + "\n"), r(line + "\r\n" + out + prompt + " ")}
}

// loginPrivileged is a login that lands at "icx00#".
func loginPrivileged() []transcript.Event {
	return append([]transcript.Event{r("\r\nicx00#")}, cmd("skip-page-display", "", "icx00#")...)
}

// loginUser is a login that lands at "icx00>" and enables with a
// password.
func loginUser() []transcript.Event {
	ev := []transcript.Event{
		r("\r\nicx00>"),
		w("enable\n"),
		r("enable\r\nPassword:"),
		secret(), // the password and its newline
		r("\r\nicx00#"),
	}
	return append(ev, cmd("skip-page-display", "", "icx00#")...)
}

func logout() []transcript.Event {
	return []transcript.Event{w("logout\n"), r("logout\r\n")}
}

// synthetic opens a replay of events under every chunking and runs f.
func synthetic(t *testing.T, enablePassword string, events []transcript.Event, f func(t *testing.T, ctx context.Context, cl *Client)) {
	t.Helper()
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) {
			tr := &transcript.Transcript{Events: events}
			cl := newReplay(tr, ch.c, t.Name())
			cl.cfg.EnablePassword = enablePassword
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := cl.Open(ctx); err != nil {
				t.Fatalf("Open: %v", err)
			}
			f(t, ctx, cl)
		})
	}
}

// used checks a replay ended exactly where its recording does. A prompt
// matches without its trailing space, so the session's reader may still
// be taking the last bytes when the operation returns; they get a moment
// to arrive.
func used(t *testing.T, cl *Client) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		err := cl.Done()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("replay not used up: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func join(parts ...[]transcript.Event) []transcript.Event {
	var out []transcript.Event
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestOpenPrivileged(t *testing.T) {
	synthetic(t, "", join(loginPrivileged(), logout()), func(t *testing.T, ctx context.Context, cl *Client) {
		if err := cl.Close(ctx); err != nil {
			t.Fatalf("Close: %v", err)
		}
		used(t, cl)
	})
}

func TestOpenEnablesFromUserExec(t *testing.T) {
	synthetic(t, "hunter2", join(loginUser(), logout()), func(t *testing.T, ctx context.Context, cl *Client) {
		if err := cl.Close(ctx); err != nil {
			t.Fatalf("Close: %v", err)
		}
		used(t, cl)
	})
}

func TestShow(t *testing.T) {
	synthetic(t, "", join(
		loginPrivileged(),
		cmd("show version", "  Version 08.0.95rT211\r\n", "icx00#"),
		logout(),
	), func(t *testing.T, ctx context.Context, cl *Client) {
		out, err := cl.Show(ctx, "show version")
		if err != nil {
			t.Fatalf("Show: %v", err)
		}
		if !strings.Contains(out, "08.0.95rT211") {
			t.Fatalf("Show = %q, want the version", out)
		}
		if err := cl.Close(ctx); err != nil {
			t.Fatalf("Close: %v", err)
		}
		used(t, cl)
	})
}

func TestSendConfig(t *testing.T) {
	// Each line is sent on its own, without running-config's
	// indentation, and the session returns to privileged exec.
	synthetic(t, "", join(
		loginPrivileged(),
		cmd("configure terminal", "", "icx00(config)#"),
		cmd("vlan 10", "", "icx00(config-vlan-10)#"),
		cmd("untagged ethe 1/1/1 to 1/1/11", "", "icx00(config-vlan-10)#"),
		cmd("end", "", "icx00#"),
		logout(),
	), func(t *testing.T, ctx context.Context, cl *Client) {
		if err := cl.SendConfig(ctx, "vlan 10\n untagged ethe 1/1/1 to 1/1/11\n"); err != nil {
			t.Fatalf("SendConfig: %v", err)
		}
		if err := cl.Close(ctx); err != nil {
			t.Fatalf("Close: %v", err)
		}
		used(t, cl)
	})
}

func TestSendConfigRejected(t *testing.T) {
	synthetic(t, "", join(
		loginPrivileged(),
		cmd("configure terminal", "", "icx00(config)#"),
		cmd("vlan x", "Invalid input -> x\r\nType ? for a list\r\n", "icx00(config)#"),
	), func(t *testing.T, ctx context.Context, cl *Client) {
		err := cl.SendConfig(ctx, "vlan x")
		if err == nil || !strings.Contains(err.Error(), "Invalid input") {
			t.Fatalf("SendConfig = %v, want the switch's rejection", err)
		}
	})
}

func TestSendConfigEmpty(t *testing.T) {
	synthetic(t, "", loginPrivileged(), func(t *testing.T, ctx context.Context, cl *Client) {
		if err := cl.SendConfig(ctx, " \n"); err == nil {
			t.Fatal("SendConfig of nothing succeeded")
		}
	})
}

func TestSendConfigAlreadyAMember(t *testing.T) {
	// FastIron refuses a port that is untagged in another VLAN with a
	// message that has no "Error" or "Invalid input" prefix. The message
	// is as the switch's owner reported it.
	synthetic(t, "", join(
		loginPrivileged(),
		cmd("configure terminal", "", "SSH@icx00(config)#"),
		cmd("vlan 40", "", "SSH@icx00(config-vlan-40)#"),
		cmd("untagged ethe 1/1/1", "Port(s) ethe 1/1/1  are already a member of VLAN 999\r\n", "SSH@icx00(config-vlan-40)#"),
	), func(t *testing.T, ctx context.Context, cl *Client) {
		err := cl.SendConfig(ctx, "vlan 40\nuntagged ethe 1/1/1")
		if err == nil || !strings.Contains(err.Error(), "already a member of VLAN 999") {
			t.Fatalf("SendConfig = %v, want the switch's refusal", err)
		}
	})
}
