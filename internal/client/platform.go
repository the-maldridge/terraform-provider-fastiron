package client

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
//
// The character before ">" or "#" may not be "-" or a space: at console
// speed "Invalid input -> badcommand123" arrives in pieces, and its
// first piece, "Invalid input ->", would otherwise read as a user exec
// prompt. A hostname ends in a letter or digit, and a default prompt
// ("ICX7150-C12-POE Router>") in a word.
var (
	userPrompt       = regexp.MustCompile(`[\w.\-@/: ]{0,62}[\w.@/:]>`)
	privilegedPrompt = regexp.MustCompile(`[\w.\-@/: ]{0,62}[\w.@/:]#`)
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
	// Recorded on icx00's console: "management-vlan" in a second VLAN
	// is refused with "ERROR: MANAGEMENT VLAN has been configured as
	// 10". Note the case and the colon; "Error -" does not catch it.
	"ERROR:",
	// Recorded on icx00's console: "manager port-list" while the
	// manager is not disabled answers "SZ is not in disabled state so
	// unable to configure" and changes nothing.
	"unable to configure",
}

// enablePasswordPrompt is what "enable" asks when it needs a password:
// "Password:", recorded on icx00 with "enable super-user-password" set.
// A wrong password answers "Error - incorrect password." (a failure
// string). With no enable password, "enable" answers "No password has
// been assigned yet..." and the prompt never shows.
var enablePasswordPrompt = channel.Contains(`(?i)password:`)

// platform describes FastIron as cmd/collect recorded it on an
// ICX7150-C12-POE running 08.0.95rT211: a login lands at ">", "enable"
// reaches "#", and "skip-page-display" turns the pager off.
//
// enablePassword answers the prompt "enable" shows when the switch is
// set up to ask for one; it may be empty.
func platform(enablePassword, previous string) *bowden.Platform {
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
		OnOpen:     onOpen(previous),
		OnClose:    onClose,
	}
}

// onOpen finds the first prompt, gets to privileged exec and turns the
// pager off.
func onOpen(previous string) func(context.Context, *bowden.Session) error {
	return func(ctx context.Context, s *bowden.Session) error {
		if _, err := s.WaitPrompt(ctx); err != nil {
			return fmt.Errorf("waiting for the first prompt: %w", err)
		}
		return settle(ctx, s, previous, "\n")
	}
}

// settle takes a session whose mode is known to privileged exec and
// turns the pager off. When "enable" refuses the enable password and a
// previous one is given, it tries that once: while the provider changes
// the switch's password, the switch still has the old one.
func settle(ctx context.Context, s *bowden.Session, previous, newline string) error {
	if err := s.Enter(ctx, ModePrivileged); err != nil {
		if previous == "" || s.Err() != nil || s.Mode() != ModeUser || !strings.Contains(err.Error(), "incorrect password") {
			return err
		}
		if err := enableWith(ctx, s, previous, newline); err != nil {
			return fmt.Errorf("enable refused both the enable password and the previous one: %w", err)
		}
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

// consoleNewline ends a line on the serial console, as a terminal's
// Enter key does.
const consoleNewline = "\r"

// Console texts, as recorded on icx00's console (08.0.95rT211) with
// "enable aaa console" and "aaa authentication login default local".
// The prompts themselves are the SSH ones without "SSH@": "icx00>".
var (
	// consolePressEnter is what an idle, logged-out console shows.
	consolePressEnter = channel.Contains(`Press Enter key to login`)
	consoleLoginName  = channel.Contains(`Please Enter Login Name:`)
	consolePassword   = channel.Contains(`Please Enter Password:`)
	// consoleMore is the pager of a session someone left mid-output,
	// which Ctrl-C quits: "--More--, next page: Space, next line:
	// Return key, quit: Control-c", as recorded on icx00's console.
	consoleMore = channel.Contains(`--More--`)
)

// consoleLoginAttempts bounds how many times the console may ask for a
// login name: the second time means the first login was refused.
const consoleLoginAttempts = 1

// consoleOnOpen logs in on the console. A console is a line that stays
// up between sessions, so it may show anything: nothing at all until a
// key is pressed, "Press Enter key to login", a login prompt, or the
// prompt of a session someone left logged in (possibly in a VLAN or
// interface context). It presses Enter, answers what it is asked, and
// then probes the prompt so the session knows its mode, before going on
// as onOpen does over SSH.
func consoleOnOpen(username, password, previous string) func(context.Context, *bowden.Session) error {
	anyPrompt := channel.PromptFunc(func(line string) bool {
		for _, re := range []*regexp.Regexp{userPrompt, privilegedPrompt, configPrompt} {
			if m := re.FindStringIndex(line); m != nil && m[0] == 0 && m[1] == len(line) {
				return true
			}
		}
		return false
	})
	return func(ctx context.Context, s *bowden.Session) error {
		ch := s.Channel()
		if err := ch.Write(ctx, []byte(consoleNewline)); err != nil {
			return fmt.Errorf("waking the console: %w", err)
		}
		logins := 0
	login:
		for {
			m, err := ch.Expect(ctx, anyPrompt, consolePressEnter, consoleLoginName, consolePassword, consoleMore)
			if err != nil {
				return fmt.Errorf("logging in on the console: %w", err)
			}
			switch m.Index {
			case 0:
				break login
			case 1:
				err = ch.Write(ctx, []byte(consoleNewline))
			case 2:
				if logins++; logins > consoleLoginAttempts {
					return errors.New("logging in on the console: the login was refused")
				}
				err = ch.SendLine(ctx, username)
			case 3:
				err = ch.WriteSecret(ctx, []byte(password+consoleNewline))
			case 4:
				// Quit the pager rather than page through the rest.
				err = ch.Write(ctx, []byte("\x03"))
			}
			if err != nil {
				return fmt.Errorf("logging in on the console: %w", err)
			}
		}
		if _, err := s.Probe(ctx); err != nil {
			return fmt.Errorf("reading the console prompt: %w", err)
		}
		return settle(ctx, s, previous, consoleNewline)
	}
}

// consoleOnClose logs out of the console. The line stays up, so instead
// of waiting for a hang-up it waits for the "Press Enter key to login"
// the console prints after a logout, for at most logoutWait.
func consoleOnClose(ctx context.Context, s *bowden.Session) error {
	ctx, cancel := context.WithTimeout(ctx, logoutWait)
	defer cancel()
	if s.Mode() == ModeConfig {
		_ = s.Enter(ctx, ModePrivileged)
	}
	if err := s.Channel().Write(ctx, []byte("logout"+consoleNewline)); err != nil {
		return err
	}
	_, _ = s.Channel().Expect(ctx, consolePressEnter)
	return nil
}

// enableWith sends "enable" from user exec and answers the password
// prompt with password.
func enableWith(ctx context.Context, s *bowden.Session, password, newline string) error {
	ch := s.Channel()
	if err := ch.Write(ctx, []byte("enable"+newline)); err != nil {
		return err
	}
	if _, err := ch.Expect(ctx, enablePasswordPrompt); err != nil {
		return err
	}
	if err := ch.WriteSecret(ctx, []byte(password+newline)); err != nil {
		return err
	}
	r, err := s.WaitPrompt(ctx)
	if err != nil {
		return err
	}
	if s.Mode() != ModePrivileged {
		return fmt.Errorf("enable answered %q", strings.TrimSpace(r.Output))
	}
	return nil
}
