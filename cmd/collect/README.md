# Fixture collector (`cmd/collect`)

Records a session with a live Ruckus FastIron switch, for the replay tests
and for writing parsers. **It talks to real hardware: run it only with the
owner's permission, against a switch they name.**

Output:

- `session.transcript`: every byte in both directions, as a bowden
  transcript. The replay tests run against it. Each section of the run is
  marked with an `N` event. The password never appears: SSH authenticates
  before the shell starts, and the console password and the enable
  password are written as secrets.
- `prompts.log`: the prompt seen in each mode.
- `errors.log`: the switch's response to deliberately bad commands (the
  source of the platform's failure strings).
- `show_version.txt`, `running_config.cfg`, `shows/*.txt`: command output.
- `summary.txt`: run status and file listing.

The run is `client.Collect`. The session opens exactly as the provider
opens it, so the login (including `enable`, if the login lands in user
exec) and `skip-page-display` are in the recording.

## Usage

```sh
export FASTIRON_HOST=...
export FASTIRON_USERNAME=...
export FASTIRON_PASSWORD=...
export FASTIRON_ENABLE_PASSWORD=...   # only if "enable" asks
export FASTIRON_OUT=/tmp/fastiron_capture   # required; outside the repository

# optional
export FASTIRON_PORT=22
export FASTIRON_INTERFACE=1/1/1     # an existing port to visit
export FASTIRON_VLAN=1              # an existing VLAN to visit
export FASTIRON_TRANSPORT=ssh       # or "exec" for the system ssh
export FASTIRON_LEGACY_SSH=true     # default; "false" disables ssh-rsa etc.
export FASTIRON_KNOWN_HOSTS=...

go run ./cmd/collect
```

Over the serial console instead of SSH, set the port (and the speed,
if not 9600) in place of `FASTIRON_HOST`:

```sh
export FASTIRON_SERIAL_DEVICE=/dev/serial/by-id/usb-FTDI_...-if00-port0
export FASTIRON_SERIAL_BAUD=9600
```

The console login is typed in the session: the username appears in
the transcript (and its `@username` header, which the replay needs),
the password is written as a secret and does not. The console prints
one character per read, so a transcript's output is split across many
events: scrub it by decoding and re-encoding it, not with `sed`.

The host key must already be in known_hosts
(`ssh-keyscan -t rsa <host> >> ~/.ssh/known_hosts`; ICX firmware
offers an RSA host key). Legacy SSH algorithms (ssh-rsa, SHA-1 key
exchanges, CBC ciphers) are on by default, because the firmware needs
them; `FASTIRON_LEGACY_SSH=false` turns them off.

Write outside the repository and review the output before copying it to
`fixtures/fastiron_<name>/`. **Replace password hashes** (`username ...
password 8 $1$...`), SNMP communities and any other secret in
`running_config.cfg`, `shows/` and `session.transcript` first. Do not
hand-edit a transcript otherwise.

## What it sends

Read-only `show` commands, plus these that are no-ops by design:

- `show badcommand123`, `show`, `show interfaces ethernet 9/9/9`:
  rejected, to capture failure strings.
- In configuration mode (`configure terminal`): `vlan <VLAN>` and
  `interface ethernet <INTERFACE>` are entered and left with `exit`, with
  no configuration lines. `badcommand123`, `vlan 99999` and
  `interface ethernet 9/9/9` are rejected.

The collector does **not** run `write memory`, so unsaved changes on the
switch stay unsaved. If `FASTIRON_VLAN` names a VLAN that does not exist,
entering it may create it; the default (1) always exists.

Sections are isolated: a failing section is listed in `summary.txt` and
the run continues unless the session itself failed. If a command is
spelled differently on the switch, only that section fails; fix
`collectShows` and re-run.
