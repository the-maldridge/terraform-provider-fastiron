// Package client drives the CLI of switches running Ruckus FastIron through a
// bowden session.
//
// It is the one place the provider and the fixture collector open,
// drive and close sessions, and it replays recorded sessions
// (transcripts) in tests without a switch.
package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/the-maldridge/bowden"
	"github.com/the-maldridge/bowden/transcript"
	"github.com/the-maldridge/bowden/transport"
	bexec "github.com/the-maldridge/bowden/transport/exec"
	bserial "github.com/the-maldridge/bowden/transport/serial"
	bssh "github.com/the-maldridge/bowden/transport/ssh"
)

// Transports Config.Transport accepts.
const (
	// TransportSSH is the built-in SSH client (the default). It
	// authenticates at the protocol layer and checks the switch's host
	// key against Config.KnownHosts.
	TransportSSH = "ssh"
	// TransportExec runs the system ssh binary, so it uses the caller's
	// ~/.ssh/config, keys and known_hosts. A program that uses it with a
	// password must call exec.AskpassMain first thing in main.
	TransportExec = "exec"
	// TransportSerial is the switch's serial console, at
	// Config.SerialDevice. The login happens in the session, at the
	// console's "Please Enter Login Name:" prompt.
	TransportSerial = "serial"
)

// DefaultBaud is the console speed of ICX switches out of the box
// (9600 8N1, as icx00's console is set).
const DefaultBaud = 9600

// Config holds everything needed to open a session to a switch.
type Config struct {
	// Host is the switch address.
	Host string
	// Port defaults to 22 when zero.
	Port int
	// Username and Password log in.
	Username string
	Password string
	// EnablePassword answers the prompt "enable" shows, when a login
	// lands in user exec and the switch asks for one.
	EnablePassword string
	// PreviousEnablePassword is tried once when "enable" refuses
	// EnablePassword, so a session still opens while the provider
	// changes the switch's enable password.
	PreviousEnablePassword string
	// Transport is TransportSSH (the default), TransportExec or
	// TransportSerial.
	Transport string
	// SerialDevice is the console's serial port for TransportSerial,
	// best given as a stable /dev/serial/by-id/... name.
	SerialDevice string
	// Baud is the console speed; 0 means DefaultBaud. The line is
	// always 8N1 without flow control.
	Baud int
	// KnownHosts is the known_hosts file the SSH transport checks the
	// host key against. Empty means ~/.ssh/known_hosts. The exec
	// transport uses ssh's own setting unless this is set.
	KnownHosts string
	// Legacy enables the key exchanges, host key types (ssh-rsa), ciphers
	// and MACs that current SSH clients disable but FastIron firmware
	// still needs. The provider defaults it on; see its legacy_ssh.
	Legacy bool
	// Record, when set, receives a transcript of the session: every byte
	// in both directions, the passwords excepted (SSH authenticates
	// before the shell starts; on a console they are written as
	// secrets, which the transcript does not keep).
	Record io.Writer
	// RecordHeader is written at the top of the transcript.
	RecordHeader []transcript.Field
}

// Client is an open (or openable) session to a switch.
type Client struct {
	dial  func(context.Context) (transport.Conn, error)
	cfg   Config
	conn  transport.Conn
	rec   *transcript.Recorder
	rp    *transcript.Replayer
	s     *bowden.Session
	label string
}

// New builds an unopened client for a live switch.
func New(cfg Config) (*Client, error) {
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	var d transport.Dialer
	switch cfg.Transport {
	case TransportSSH, "":
		kh := cfg.KnownHosts
		if kh == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, fmt.Errorf("fastiron: finding known_hosts: %w", err)
			}
			kh = filepath.Join(home, ".ssh", "known_hosts")
		}
		d = bssh.Config{
			Addr:       net.JoinHostPort(strings.Trim(cfg.Host, "[]"), strconv.Itoa(cfg.Port)),
			User:       cfg.Username,
			Password:   cfg.Password,
			KnownHosts: kh,
			Legacy:     cfg.Legacy,
		}
	case TransportSerial:
		if cfg.SerialDevice == "" {
			return nil, errors.New("fastiron: the serial transport needs a serial device")
		}
		if cfg.Baud == 0 {
			cfg.Baud = DefaultBaud
		}
		// Not exclusive-off, not HangupOnClose: one program at a time
		// types on a console, and dropping DTR resets some adapters.
		d = bserial.Config{Device: cfg.SerialDevice, Baud: cfg.Baud}
		return &Client{dial: d.Dial, cfg: cfg, label: cfg.SerialDevice}, nil
	case TransportExec:
		d = bexec.Config{
			Host:       cfg.Host,
			Port:       cfg.Port,
			User:       cfg.Username,
			Password:   cfg.Password,
			KnownHosts: cfg.KnownHosts,
			Options:    legacyOptions(cfg.Legacy),
		}
	default:
		return nil, fmt.Errorf("fastiron: unknown transport %q (expected %q, %q or %q)", cfg.Transport, TransportSSH, TransportExec, TransportSerial)
	}
	return &Client{dial: d.Dial, cfg: cfg, label: cfg.Host}, nil
}

// NewFromFixture builds a client that replays the transcript at path
// instead of connecting to a switch. Chunking decides how recorded reads
// are delivered: tests run all three, so a session must not depend on
// how output happens to split. Done reports whether the replay was used
// up.
func NewFromFixture(path string, chunking transcript.Chunking) (*Client, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("fastiron: reading fixture: %w", err)
	}
	defer f.Close()
	tr, err := transcript.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("fastiron: reading fixture %s: %w", path, err)
	}
	return newReplay(tr, chunking, path), nil
}

func newReplay(tr *transcript.Transcript, chunking transcript.Chunking, label string) *Client {
	rp := transcript.NewReplayer(tr, transcript.ReplayOptions{Chunking: chunking})
	// A console recording logs in inside the session, so the replay
	// needs the transport and the username it typed (the password is a
	// secret write, matched whatever it is).
	cfg := Config{}
	cfg.Transport, _ = tr.Get("transport")
	cfg.Username, _ = tr.Get("username")
	return &Client{
		dial:  func(context.Context) (transport.Conn, error) { return rp, nil },
		cfg:   cfg,
		rp:    rp,
		label: label,
	}
}

// console reports whether the session runs over the serial console.
func (cl *Client) console() bool { return cl.cfg.Transport == TransportSerial }

// newline is what ends a line: the console takes "\r", SSH "\n".
func (cl *Client) newline() string {
	if cl.console() {
		return consoleNewline
	}
	return "\n"
}

// platform is the FastIron platform for this client's transport.
func (cl *Client) platform() *bowden.Platform {
	p := platform(cl.cfg.EnablePassword, cl.cfg.PreviousEnablePassword)
	if cl.console() {
		p.Newline = consoleNewline
		p.OnOpen = consoleOnOpen(cl.cfg.Username, cl.cfg.Password, cl.cfg.PreviousEnablePassword)
		p.OnClose = consoleOnClose
	}
	return p
}

// Open connects, logs in and gets the session to a privileged exec
// prompt with paging and line wrapping off.
func (cl *Client) Open(ctx context.Context) error {
	conn, err := cl.dial(ctx)
	if err != nil {
		return fmt.Errorf("fastiron: connecting to %s: %w", cl.label, err)
	}
	if cl.cfg.Record != nil {
		enc, err := transcript.NewEncoder(cl.cfg.Record, cl.cfg.RecordHeader)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("fastiron: starting the transcript: %w", err)
		}
		cl.rec = transcript.NewRecorder(conn, enc)
		conn = cl.rec
	}
	cl.conn = conn
	s, err := bowden.Open(ctx, conn, cl.platform(), bowden.Options{})
	if err != nil {
		return fmt.Errorf("fastiron: opening session to %s: %w", cl.label, err)
	}
	cl.s = s
	return nil
}

// Close logs out and closes the connection.
func (cl *Client) Close(ctx context.Context) error {
	if cl.s == nil {
		if cl.conn != nil {
			return cl.conn.Close()
		}
		return nil
	}
	err := cl.s.Close(ctx)
	if cl.rec != nil {
		err = errors.Join(err, cl.rec.Err())
	}
	if err != nil {
		return fmt.Errorf("fastiron: closing session: %w", err)
	}
	return nil
}

// Done reports whether a replayed session used up its recording: every
// recorded write was made and all recorded output read. It is nil for a
// live session.
func (cl *Client) Done() error {
	if cl.rp == nil {
		return nil
	}
	return cl.rp.Done()
}

// Note marks a section in the recording of a session, if it is being
// recorded.
func (cl *Client) Note(text string) {
	if cl.rec != nil {
		cl.rec.Note(text)
	}
}

// Send sends one command in mode and returns its output. A command the
// switch rejects (see failures) returns its output and a
// *bowden.RejectedError.
func (cl *Client) Send(ctx context.Context, mode, input string) (string, error) {
	if cl.s == nil {
		return "", errors.New("fastiron: session is not open")
	}
	r, err := cl.s.Send(ctx, mode, input)
	out := ""
	if r != nil {
		out = r.Output
	}
	if err != nil {
		return out, fmt.Errorf("fastiron: sending %q: %w", input, err)
	}
	return out, nil
}

// Show runs a show command in privileged exec and returns its output.
func (cl *Client) Show(ctx context.Context, command string) (string, error) {
	return cl.Send(ctx, ModePrivileged, command)
}

// Save writes the running config to the startup config ("write memory").
func (cl *Client) Save(ctx context.Context) error {
	_, err := cl.Send(ctx, ModePrivileged, "write memory")
	return err
}

// Enter moves the session to mode.
func (cl *Client) Enter(ctx context.Context, mode string) error {
	if cl.s == nil {
		return errors.New("fastiron: session is not open")
	}
	if err := cl.s.Enter(ctx, mode); err != nil {
		return fmt.Errorf("fastiron: entering %s: %w", mode, err)
	}
	return nil
}

// Prompt sends an empty line and returns the prompt that answers it,
// without trailing spaces. The provider checks it before reusing an
// idle session. A line that is not a known prompt is an error.
func (cl *Client) Prompt(ctx context.Context) (string, error) {
	if cl.s == nil {
		return "", errors.New("fastiron: session is not open")
	}
	cl.s.Channel().Discard()
	if err := cl.s.Channel().Write(ctx, []byte(cl.newline())); err != nil {
		return "", fmt.Errorf("fastiron: probing: %w", err)
	}
	r, err := cl.s.WaitPrompt(ctx)
	if err != nil {
		return "", fmt.Errorf("fastiron: probing: %w", err)
	}
	return r.Prompt, nil
}

// SendConfig sends configuration in configuration mode and returns to
// privileged exec. It is the unit of every resource change.
//
// input may span lines: FastIron takes configuration one line at a time and
// prints a prompt after each, so each line is sent on its own, without
// the indentation running-config uses. A line that enters a context
// ("vlan 10") stays in configuration mode, whose prompt covers every
// context.
//
// Returning to privileged exec is best effort: the change has been
// applied by then and must not be reported as failed. A session left elsewhere fails the provider's probe and is
// replaced.
func (cl *Client) SendConfig(ctx context.Context, input string) error {
	if cl.s == nil {
		return errors.New("fastiron: session is not open")
	}
	var lines []string
	for _, line := range strings.Split(input, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return errors.New("fastiron: sending config: empty input")
	}
	_, err := cl.s.SendLines(ctx, ModeConfig, lines)
	if err != nil {
		return fmt.Errorf("fastiron: sending config: %w", err)
	}
	_ = cl.s.Enter(ctx, ModePrivileged)
	return nil
}

// legacyOptions are the ssh -o settings that match bowden's Legacy mode
// for the exec transport.
func legacyOptions(legacy bool) []string {
	if !legacy {
		return nil
	}
	return []string{
		"KexAlgorithms=+diffie-hellman-group14-sha1,diffie-hellman-group1-sha1",
		"HostKeyAlgorithms=+ssh-rsa",
		"PubkeyAcceptedAlgorithms=+ssh-rsa",
		"Ciphers=+aes128-cbc,aes192-cbc,aes256-cbc,3des-cbc",
		"MACs=+hmac-sha1",
	}
}
