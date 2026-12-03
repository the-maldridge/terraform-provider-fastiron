package client

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-maldridge/bowden/transcript"
)

// Recorded on icx00 over SSH with a throwaway enable password set:
// "enable" asks "Password:", the right one reaches "#", and a wrong one
// answers "Error - incorrect password." and fails the open at once.
func TestEnablePasswordReplay(t *testing.T) {
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) { testEnablePasswordReplay(t, ch.c) })
	}
}

func testEnablePasswordReplay(t *testing.T, c transcript.Chunking) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := NewFromFixture(fixtureDir+"enable_password.transcript", c)
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.Open(ctx); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if p, err := cl.Prompt(ctx); err != nil || p != "SSH@icx00#" {
		t.Fatalf("prompt %q, %v", p, err)
	}

	cl, err = NewFromFixture(fixtureDir+"enable_password_wrong.transcript", c)
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.Open(ctx); err == nil || !strings.Contains(err.Error(), "incorrect password") {
		t.Fatalf("Open: %v", err)
	}
}

// Recorded on icx00 while its enable password was the previous one:
// "enable" refuses the new password, the client sends "enable" again
// with the previous one and reaches "#". When that is refused too, the
// open fails at once.
func TestPreviousEnablePasswordReplay(t *testing.T) {
	for _, ch := range chunkings {
		t.Run(ch.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			open := func(name, previous string) (*Client, error) {
				cl, err := NewFromFixture(fixtureDir+name, ch.c)
				if err != nil {
					t.Fatal(err)
				}
				cl.cfg.PreviousEnablePassword = previous
				return cl, cl.Open(ctx)
			}
			cl, err := open("enable_password_previous.transcript", "old")
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if p, err := cl.Prompt(ctx); err != nil || p != "SSH@icx00#" {
				t.Fatalf("prompt %q, %v", p, err)
			}
			if _, err := open("enable_password_previous.transcript", ""); err == nil || !strings.Contains(err.Error(), "incorrect password") {
				t.Fatalf("without a previous password: %v", err)
			}
			if _, err := open("enable_password_previous_wrong.transcript", "old"); err == nil || !strings.Contains(err.Error(), "refused both") {
				t.Fatalf("wrong previous password: %v", err)
			}
		})
	}
}
