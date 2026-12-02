package client

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/the-maldridge/bowden"
	"github.com/the-maldridge/bowden/channel"
	"github.com/the-maldridge/bowden/term"
)

// Modes of a FastIron session.
const (
	// ModeUser is user exec ("icx00>"), where a login may land.
	ModeUser = "user_exec"
	// ModePrivileged is privileged exec ("icx00#").
	ModePrivileged = "privileged_exec"
	// ModeConfig is configuration mode and every context under it:
	// "icx00(config)#", "icx00(config-vlan-10)#",
	// "icx00(config-if-e1000-1/3/1)#".
	ModeConfig = "configuration"
)

// Prompts, as recorded from an ICX7150-C12-POE on 08.0.95rT211 over SSH:
// "SSH@icx00>", "SSH@icx00#", "SSH@icx00(config)#",
// "SSH@icx00(config-vlan-1)#" and "SSH@icx00(config-if-e1000-1/1/1)#".
// The "SSH@" prefix is the connection type, which is why the character
// class allows "@". No space follows the prompt. A hostname cannot contain "(" or ")", so the privileged prompt leaves them out of
// its character class and cannot match a configuration prompt.
var (
	userPrompt       = regexp.MustCompile(`[\w.\-@/: ]{1,63}>`)
	privilegedPrompt = regexp.MustCompile(`[\w.\-@/: ]{1,63}#`)
	configPrompt     = regexp.MustCompile(`[\w.\-@/: ]{1,63}\([\w.\-@/:]{1,63}\)#`)
)

// failures are the substrings that mean the switch rejected a command.
// The first, "Incomplete command.", and "Error -" ("Error - Invalid vlan 99999. Valid
// range is between 1 and 4095"), were recorded. "Ambiguous input" was
// not seen and is a guess. The already-a-member message below was
// reported by the switch's owner, not recorded.
var failures = []string{
	"Invalid input ->",
	"Incomplete command.",
	"Ambiguous input",
	"Error -",
	// A port that is untagged in one VLAN cannot be made untagged in
	// another: "Port(s) ethe 1/1/1  are already a member of VLAN 999".
	// It carries no "Error" or "Invalid input" prefix.
	"are already a member of VLAN",
}

// enablePasswordPrompt is what "enable" asks when it needs a password.
// UNVERIFIED: the recorded switch has no enable password and answers
// "No password has been assigned yet..." with a privileged prompt.
var enablePasswordPrompt = channel.Contains(`(?i)password:`)

// platform describes FastIron as cmd/collect recorded it on an
// ICX7150-C12-POE running 08.0.95rT211: a login lands at ">", "enable"
// reaches "#", and "skip-page-display" turns the pager off. Only the
// enable password prompt is a guess.
//
// enablePassword answers the prompt "enable" shows when the switch is
// set up to ask for one; it may be empty.
func platform(enablePassword string) *bowden.Platform {
	return &bowden.Platform{
		Name: "ruckus_fastiron",
		Modes: []bowden.Mode{
			{Name: ModeUser, Prompt: userPrompt},
			{Name: ModePrivileged, Prompt: privilegedPrompt},
			{Name: ModeConfig, Prompt: configPrompt},
		},
		Transitions: []bowden.Transition{
			{
				From: ModeUser, To: ModePrivileged,
				Send: []string{"enable"},
				Steps: []channel.Step{{
					Name:   "enable password",
					When:   enablePasswordPrompt,
					Send:   enablePassword,
					Secret: true,
					Once:   true,
				}},
			},
			{From: ModePrivileged, To: ModeConfig, Send: []string{"configure terminal"}},
			{From: ModeConfig, To: ModePrivileged, Send: []string{"end"}},
		},
		Failures:   failures,
		Normalizer: term.VTLines,
		OnOpen:     onOpen,
		OnClose:    onClose,
	}
}

// onOpen finds the first prompt, gets to privileged exec and turns the
// pager off.
func onOpen(ctx context.Context, s *bowden.Session) error {
	if _, err := s.WaitPrompt(ctx); err != nil {
		return fmt.Errorf("waiting for the first prompt: %w", err)
	}
	if err := s.Enter(ctx, ModePrivileged); err != nil {
		return err
	}
	// A "--More--" stop would hold every later command hostage.
	if _, err := s.Send(ctx, ModePrivileged, "skip-page-display"); err != nil {
		return fmt.Errorf("turning the pager off: %w", err)
	}
	return nil
}

// logoutWait bounds logging out, from "logout" to the switch hanging up.
const logoutWait = 2 * time.Second

// onClose logs out and reads until the switch hangs up. The connection
// is closed after logoutWait whatever happened, so a failed logout never
// fails Close. It never saves: that is save_config's job.
func onClose(ctx context.Context, s *bowden.Session) error {
	ctx, cancel := context.WithTimeout(ctx, logoutWait)
	defer cancel()
	if s.Mode() == ModeConfig {
		// Best effort; "logout" is not valid in configuration mode.
		_ = s.Enter(ctx, ModePrivileged)
	}
	if err := s.Channel().Write(ctx, []byte("logout\n")); err != nil {
		return err
	}
	_, _ = s.Channel().WaitClosed(ctx)
	return nil
}
