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
