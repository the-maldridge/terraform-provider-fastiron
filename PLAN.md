# Implementation plan: terraform-provider-fastiron

A Terraform provider (`registry.terraform.io/the-maldridge/fastiron`,
resource prefix `fastiron_`) for Ruckus FastIron (ICX) switches. It is a
sibling of `terraform-provider-aoss` and copies its structure: bowden over
SSH, TextFSM/regex parsing of `show` output, the Terraform Plugin
Framework (protocol 6), and one global switch lock with a per-run show cache.
Read `~/Documents/terraform-provider-aoss/AGENTS.md` first; this plan only
records what differs.

The target config is `icx00` (ICX7150-C12-POE, FastIron 08.0.95rT211). It
is not committed; it is the source of truth for what the first release
must manage. Everything marked **VERIFY** is an assumption from FastIron
documentation and memory that must be checked against a real switch, which
needs the owner's permission (see AGENTS.md).

## 1. What is in icx00, and where it goes

| Config | Resource / data source | Notes |
|---|---|---|
| `ver 08.0.95rT211` | data source `fastiron_version` | Read-only. Parse `show version`. |
| `stack unit 1` / `module N ...` | data source `fastiron_stack` (later) | Hardware layout, fixed by the chassis. Not manageable; do not make it a resource. Parsers must still recognise and skip it. |
| `hostname icx00` | `fastiron_hostname` | Singleton. |
| `vlan N name X by port` + `tagged`/`untagged ethe ...` | `fastiron_vlan` | Id, name, tagged and untagged port sets. `by port` is the only type supported. VLAN 1 is the default and cannot be deleted: on delete of it, reset instead. |
| `management-vlan` (inside `vlan 30`) | `fastiron_management_vlan` | Singleton pointing at a VLAN id, as `aoss_management_vlan` does. Lives inside the VLAN block, so the VLAN parser must expose it. |
| `aaa authentication web-server default local` | `fastiron_aaa` | One resource, three attributes: `web_server`, `login`, plus `enable_console`. Method lists are ordered (`local`, `radius`, `tacacs+`, ...). Split later if it grows. |
| `aaa authentication login default local` | (same) | |
| `enable aaa console` | (same) | Boolean. |
| `no telnet server` | `fastiron_management_services` | Telnet, SSH, web. A `no` line means a default-on service is off; absence means default. Model as booleans with the default stated in the docs. |
| `username super password 8 $1$...` | `fastiron_user` | Credential handling is the hard part, see 4. |
| `manager registrar`, `manager port-list 987` | `fastiron_manager` | Singleton: `registrar` bool and `port_list`. Ruckus SmartZone/Cloud-manager hooks. |
| `interface ethernet 1/3/1` + `dhcp snooping trust` | `fastiron_interface` | Per-port: name, enabled, dhcp_snooping_trust, and later speed, PoE, etc. Only non-default lines appear in running-config. |
| `ip dhcp snooping vlan 10 15 25` | `fastiron_dhcp_snooping` | Set of VLAN ids; a global enable may be needed **VERIFY**. |
| `!`, `end` | | Separators and terminator: parsers skip `!` and stop at `end`. |

Not in icx00 but expected next (tier 2, only after tier 1 is done):
`fastiron_static_route`, `fastiron_ve` (routed interface), `fastiron_lag`,
`fastiron_spanning_tree`, `fastiron_snmp_community`, `fastiron_ntp`,
`fastiron_system_settings`. Do not build these speculatively; capture a
fixture with them first.

## 2. FastIron differences that shape the code

- **Port naming** is `unit/slot/port` (`1/1/12`), not a bare number. A
  member reference is canonical `1/3/1`. Ranges are `ethe A to B`, a
  line may carry several `ethe` clauses, and lines carry trailing spaces
  (`ethe 1/3/2 `). Write a `PortRef` parser/range expander in
  `internal/client/member.go`, and a custom framework element type like
  aoss's `memberType` for set attributes. Range emission must compress
  consecutive ports **within one unit/slot** only.
- **Config contexts**: `vlan 10`, `interface ethernet 1/3/1`. Indentation
  is one space and nested lines have no explicit exit; `!` separates
  blocks. The parser tracks the current block by indentation, like aoss.
- **Modes and prompts** **VERIFY**: user exec `icx00>`, privileged
  `icx00#`, config `icx00(config)#`, VLAN `icx00(config-vlan-10)#`,
  interface `icx00(config-if-e1000-1/3/1)#`. As in aoss, `ModeConfig`
  covers every `(config...)` prompt, and the privileged pattern excludes
  parentheses. A login may land in `>`; `OnOpen` must send `enable`
  (and an enable password if the switch asks) to reach `#`. This needs a
  provider attribute `enable_password` (optional, sensitive,
  `FASTIRON_ENABLE_PASSWORD`). With `enable aaa console` set, the enable
  step is authenticated via AAA as well **VERIFY**.
- **Transitions**: `configure terminal` into config, `end` out. Same as aoss.
- **Pager**: `skip-page-display` in privileged exec **VERIFY**. FastIron
  also wraps differently from AOS-S; check whether a width command exists
  (`terminal length 0`/`terminal width`) **VERIFY**.
- **Failures** **VERIFY**: `Invalid input -> ...`, `Incomplete command.`,
  `Error - ...`, `Ambiguous input`, plus VLAN/port errors such as a port
  already untagged in another VLAN. Collect the real strings.
- **Untagged move semantics** **VERIFY**: whether adding a port as
  untagged in VLAN 30 while it is untagged in VLAN 10 moves it or errors.
  `BuildVLANConfig` must emit `no untagged` before `untagged` when needed,
  and `fastiron_vlan` resources that swap ports will otherwise race. Also
  whether `no vlan N` prompts for confirmation, which decides if
  `RemoveVLAN` needs a `Dialog` step.
- **Default VLAN**: ports leave VLAN 1 implicitly when added elsewhere,
  which is why `vlan 1` shows no members in icx00. A port assigned to no
  other VLAN reappears in VLAN 1. Treat VLAN 1 membership as computed.
- **Banner / login legend**: unknown **VERIFY**; capture `OnOpen` flow in
  the transcript.
- **Save**: `write memory`, as in aoss; `save_config` carries over.
- **Passwords** appear in running-config as `username NAME password 8 HASH`
  (`$1$` MD5-crypt). The cleartext never comes back.

### Findings from the first recording (icx00, 2026-12-02)

Confirmed: prompts (`SSH@icx00>`, `#`, `(config)#`, `(config-vlan-1)#`,
`(config-if-e1000-1/1/1)#`; no trailing space), login lands at `>`,
`enable` needs no password on this switch, `skip-page-display`,
`configure terminal` / `end`, failure strings `Invalid input ->`,
`Incomplete command.`, `Error -`.

New facts that change the design:

- **`show running-config` masks the user password**
  (`username super password .....`), as does `show configuration`.
  `show users` prints it: `super  $1$...  enabled  0  enabled  Never`
  (name, hash, encrypt, priv, status, expire). `fastiron_user` reads the
  hash from there, so the `password_hash` design in section 4 works with
  drift detection. Writing it is still to be verified (`username super
  password 8 <hash>` is what the supplied config uses).
- This is an L2 (`BASE_SOFT_PACKAGE`) image: `show ip route` does not
  exist. Static routes and `ve` interfaces may be unavailable; keep them
  out of scope until a router image is recorded.
- The running config also carries `ip address ... dynamic`,
  `ip dns ...`, and `default-gateway ... dynamic` inside the management
  VLAN. These are DHCP-learned and must be ignored by the parsers, not
  treated as config to manage.
- VLAN 1 has no member lines in the config while `show vlan` lists its
  untagged ports; ports that are tagged in other VLANs and untagged in
  one (1/1/12 in VLANs 10, 15 and 30) appear in both lists.
- Config output has many blank `!` runs and trailing spaces, and CRLF
  line ends.

Also recorded and usable as parser input: `show dhcp snooping vlan`
(`show ip dhcp snooping vlan N`), `show aaa` (no TACACS/RADIUS),
`show ip ssh`, `show interfaces brief`, `show vlan`, `show arp`, LLDP.
The fixture is `fixtures/fastiron_icx00/`; only its domain name was
scrubbed (to `example.net`).

Settled by the `fastiron_tf` tests on icx00 (2026-12-02): `no vlan N`
asks no confirmation; moving an untagged port between VLANs needs
`no untagged` in the old VLAN first, except from VLAN 1, which lets go
by itself; a port leaving its untagged VLAN falls back to VLAN 1;
`vlan N name X` renames. Still unverified: the enable password prompt.

## 3. Repository layout

Same as aoss with `aoss` renamed to `fastiron`:

```
main.go
internal/provider/    provider.go session.go helpers.go member_type.go resource_*.go datasource_*.go
internal/client/      client.go platform.go collect.go parse.go member.go vlan.go interface.go ...
cmd/collect/          fixture collector (live switch; only run with permission)
fixtures/fastiron_icx00/
templates/ examples/ docs/ (docs generated by tfplugindocs)
```

Module `github.com/the-maldridge/terraform-provider-fastiron`, Go and
dependency versions copied from the aoss `go.mod`, bowden as an ordinary
requirement (no committed `go.work`). Error prefix `fastiron:`.
Provider config: `host`, `username`, `password`, `enable_password`,
`session_idle_timeout`, `save_config`, env vars `FASTIRON_*`.

Where practical, lift code from aoss rather than rewrite it: `session.go`,
`helpers.go`, the transport selection in `client.go`, the replay test
harness. Differences are the platform, the parsers and the builders. Copy,
do not import: the two providers must release independently.

## 4. Design decisions to settle before the relevant segment

1. **`fastiron_user` passwords.** The switch stores a salted hash, so a
   plaintext attribute cannot be diffed against it. Options: (a)
   `password_hash` only (user supplies a `$1$` hash; fully declarative,
   importable), (b) write-only plaintext `password` via the framework's
   write-only attributes, applied on create and when the value changes,
   with the hash read back as computed. Recommendation: **(a) for v0.1**,
   since it needs no hash comparison; add (b) later. Both must be
   `Sensitive`.
2. **`fastiron_aaa` as one resource or three.** One, until a second
   switch needs a different shape.
3. **Port attribute naming** in `fastiron_vlan`: `tagged_ports` and
   `untagged_ports` as sets of `1/1/12` strings, matching aoss's
   `tagged`/`untagged` naming if it uses them there (check when copying).

## 5. Segments (one feature branch each)

Each segment is a branch off `master`, finished with `make fmt vet test`,
and fast-forwarded into `master`. Names are suggestions.

0. `plan/initial-mapping` (this document and AGENTS.md).
1. `scaffold`: go.mod, `main.go`, provider, session, helpers, empty
   client with `platform.go` (prompts and modes from section 2, still
   unverified), `TestProvider`, Makefile, `.gitignore`, goreleaser and CI
   copied from aoss. Builds with `CGO_ENABLED=0`.
2. `collector`: `Collect` and `cmd/collect` for FastIron, plus a
   synthetic transcript (as `vlan_delete_test.go` does) so session code is
   testable without hardware. **Hardware step:** recording
   `fixtures/fastiron_icx00/` from the real switch, with explicit
   permission. Review the output outside the repo before committing, and
   scrub the password hash from anything committed.
3. `data-version`: `fastiron_version` and the `show version` parser.
   Also the first fixture-driven client tests. Proves `OnOpen`, prompts and
   failures.
4. `hostname`: smallest full resource, validates the whole stack
   (read, build, send, delete, import, docs).
5. `port-ref`: `PortRef`, range expansion/compression, the custom set
   element type. Pure code, heavily tested.
6. `vlan`: `fastiron_vlan` and the running-config VLAN block parser with
   `BuildVLANConfig`, VLAN 1 handling, delete flow.
7. `management-vlan`.
8. `interface`: `fastiron_interface`, starting with `dhcp snooping trust`
   and a name/enabled pair.
9. `dhcp-snooping`.
10. `aaa`.
11. `management-services` (telnet and friends).
12. `user`.
13. `manager`.
14. `lag`: `fastiron_lag` (FastIron's trunk: `lag NAME static|dynamic
    id N`, `ports ethe ...`, deploy). The most important gap: uplinks
    need it, and today `ParseRunningConfigInterfaces` skips `lag` blocks
    and `fastiron_vlan` knows nothing of LAG members. Teach both, and the
    port type, about LAGs. Verify the block format, the deploy step and
    how VLAN membership of a LAG prints, on spare ports, with
    permission.
15. `spanning-tree`: `fastiron_spanning_tree` (whether it runs, mode,
    bridge priority) and `fastiron_spanning_tree_port` (port priority),
    after aoss's pair. icx00's config has no `spanning-tree` line, so
    first read (read-only) what runs by default and whether it is set
    per VLAN or globally. Changing it re-converges ports: test on a quiet
    VLAN, with permission.
16. `data-interfaces`: `fastiron_interfaces` data source, every port and
    LAG (`show interfaces brief`), after aoss's `aoss_interfaces`, so
    configurations can iterate over ports.
17. `enable-password`: `fastiron_enable_password` (`enable
    super-user-password`, given as a hash if the switch takes one).
    Without it the privilege levels of `fastiron_user` do not hold (a
    read-only user reached `#`). The provider's `enable_password` path
    and the enable prompt are still unverified: verify them in the same
    segment, over the console, before setting it over SSH, so the
    provider cannot lock itself out.
18. `ntp`: `fastiron_ntp` (`clock timezone`, the `ntp` block's
    `server` lines). icx00's clock reads January 2025.
19. `snmp`: `fastiron_snmp_community` (`snmp-server community NAME
    ro|rw`), after aoss. The community string is sensitive and is in
    state.
20. `igmp`: IGMP snooping per VLAN (`ip multicast` and per-VLAN
    `multicast` on FastIron; verify), after aoss's `aoss_igmp`.
21. `release-prep`: README, examples, `make docs`, CHANGELOG `v0.1.0`.
    Tagging is the owner's decision.

Smaller additions to fold into a segment above or their own:

- The switch's own IP address. On the L2 image it follows the management
  VLAN (`ip dhcp-client`, `default-gateway ... dynamic`; icx00 is on
  DHCP). aoss has `vlan.dhcp`; a FastIron equivalent should manage DHCP
  versus a static `ip address` and `default-gateway`. Moving the
  management VLAN without it leaves the switch unreachable until DHCP
  answers on the new VLAN.
- The TFTP server in `fastiron_management_services` (aoss has
  `tftp_server`); find the FastIron command first.
- Syslog (`logging host`).

aoss resources with no FastIron counterpart, not to port as they are:
`aoss_primary_vlan` (nearest: `default-vlan-id`), `aoss_system_settings`
(HPE transceivers, auto-update, HPE Activate),
`aoss_authorization_group` and `aoss_command_authorization` (FastIron
uses privilege levels, which `fastiron_user` sets), and
`aoss_static_route` (icx00's L2 image has a default gateway but no
routing table).

Segments 3 to 20 each need a parser, `Build*Config`, a resource, an
example, tests against the fixture (and `core0Without`-style helpers to
remove a feature from the baseline config), and a `halfRead` case so an
unrecognised line is rejected rather than silently dropped.

## 6. Testing without hardware

- Parser and builder tests run on `icx00` text copied into
  `fixtures/fastiron_icx00/running_config.cfg` with the password hash
  replaced. No test contacts a switch.
- Session tests replay bowden transcripts under all three chunkings.
- Anything not covered by the one recorded switch is covered by
  hand-written transcripts, clearly marked synthetic, until a recording
  exists. Whenever a synthetic transcript guesses at device behaviour,
  list it under **VERIFY** and ask the owner to run the collector.

## 7. Hardware requests that will be needed

Each of these is a request to the owner, never run unprompted:

1. Open an SSH session and record login, `enable`, pager and prompt
   behaviour (read-only).
2. Run the show commands listed in `Collect` (read-only).
3. Anything that changes config: VLAN create/delete, untagged move, user
   create. Prefer a lab switch or a throwaway VLAN id, and say exactly
   which commands will run before asking.
