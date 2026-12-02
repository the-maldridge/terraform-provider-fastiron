package client

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-maldridge/bowden/transcript"
)

// The console texts here are those recorded from icx00's console
// (fixtures/fastiron_icx00_console); the states a console is found in,
// other than the recorded "Please Enter Login Name:", are SYNTHETIC.

// ccmd is a console command: written with "\r", echoed with "\r\r\n".
func ccmd(line, out, prompt string) []transcript.Event {
	return []transcript.Event{w(line + "\r"), r(line + "\r\r\n" + out + prompt)}
}

// consoleLogin answers the login prompts as recorded, landing at ">".
func consoleLogin() []transcript.Event {
	return []transcript.Event{
		r("\r\r\n\r\nUser Access Verification\r\n\r\nPlease Enter Login Name:"),
		w("super\r"),
		r(" super\r\r\nPlease Enter Password:"),
		secret(),
		r(" \r\nUser login successful.\r\n\r\nicx00>"),
	}
}

// consoleSettle is the probe of the prompt (in mode prompt), enable if
// needed, and the pager off.
func consoleSettle(prompt string, enable bool) []transcript.Event {
	ev := []transcript.Event{w("\r"), r("\r\r\n" + prompt)}
	if enable {
		ev = append(ev, ccmd("enable", "No password has been assigned yet...\r\n", "icx00#")...)
	}
	return append(ev, ccmd("skip-page-display", "Disable page display mode\r\n", "icx00#")...)
}

func consoleLogout() []transcript.Event {
	return []transcript.Event{w("logout\r"), r("logout\r\r\n\r\n\r\nPress Enter key to login\r")}
}

// consoleReplay opens a console replay of events under every chunking
// and runs f, or, with wantErr, checks Open fails with it.
func consoleReplay(t *testing.T, events []transcript.Event, wantErr string, f func(t *testing.T, ctx context.Context, cl *Client)) {
	t.Helper()
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) {
			tr := &transcript.Transcript{
				Header: []transcript.Field{{Key: "transport", Value: TransportSerial}, {Key: "username", Value: "super"}},
				Events: events,
			}
			cl := newReplay(tr, ch.c, t.Name())
			cl.cfg.Password = "secret"
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := cl.Open(ctx)
			if wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), wantErr) {
					t.Fatalf("Open: %v, want an error containing %q", err, wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			f(t, ctx, cl)
		})
	}
}

func TestConsoleLogin(t *testing.T) {
	events := join(
		[]transcript.Event{w("\r")},
		consoleLogin(),
		consoleSettle("icx00>", true),
		ccmd("show clock", "12:00:00 GMT+00 Wed Dec 02 2026\r\n", "icx00#"),
		consoleLogout(),
	)
	consoleReplay(t, events, "", func(t *testing.T, ctx context.Context, cl *Client) {
		out, err := cl.Show(ctx, "show clock")
		if err != nil || !strings.Contains(out, "2026") {
			t.Fatalf("Show = %q, %v", out, err)
		}
		if err := cl.Close(ctx); err != nil {
			t.Fatal(err)
		}
		used(t, cl)
	})
}

func TestConsolePressEnter(t *testing.T) {
	events := join(
		[]transcript.Event{w("\r"), r("\r\n\r\n\r\nPress Enter key to login\r\n"), w("\r")},
		consoleLogin(),
		consoleSettle("icx00>", true),
		consoleLogout(),
	)
	consoleReplay(t, events, "", func(t *testing.T, ctx context.Context, cl *Client) {
		if err := cl.Close(ctx); err != nil {
			t.Fatal(err)
		}
		used(t, cl)
	})
}

// A console left logged in, in a VLAN context: no login, and "end"
// back to privileged exec.
func TestConsoleLeftLoggedIn(t *testing.T) {
	events := join(
		[]transcript.Event{w("\r"), r("\r\r\nicx00(config-vlan-10)#")},
		[]transcript.Event{w("\r"), r("\r\r\nicx00(config-vlan-10)#")},
		ccmd("end", "", "icx00#"),
		ccmd("skip-page-display", "Disable page display mode\r\n", "icx00#"),
		consoleLogout(),
	)
	consoleReplay(t, events, "", func(t *testing.T, ctx context.Context, cl *Client) {
		if err := cl.Close(ctx); err != nil {
			t.Fatal(err)
		}
		used(t, cl)
	})
}

// A refused login brings the login prompt back (the refusal text is a
// guess); it must fail rather than retry or wait for a prompt.
func TestConsoleLoginRefused(t *testing.T) {
	events := join(
		[]transcript.Event{w("\r")},
		consoleLogin()[:4],
		[]transcript.Event{r(" \r\nLogin incorrect.\r\n\r\nPlease Enter Login Name:")},
	)
	consoleReplay(t, events, "login was refused", nil)
}
