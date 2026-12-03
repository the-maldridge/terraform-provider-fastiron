# Handoff: state of the work, and how to resume

Written 2026-12-02 when the work moved to a machine inside the bastion
network. Read this, `PLAN.md` and `AGENTS.md`; delete this file when it
stops being useful. Everything here is committed, so a copy of the
repository carries it.

## Rules from the owner (they apply to the next session too)

- Commits happen on `master`. History is a straight line: **never a merge
  commit, only fast-forward** (`git merge --ff-only`). The repo is set to
  `merge.ff = only`, `pull.ff = only` in `.git/config`.
- **Work on feature branches, one scoped segment each**, then fast-forward
  `master` to it. Commit messages are short and imperative, ending with
  the `Co-Authored-By` line the harness gives.
- **Never commit `icx00`** (the owner's switch config). It sits untracked
  in the repo root and is excluded by `.git/info/exclude` (`/icx00`,
  `/collect`). If you copy the repo, `.git/info/exclude` must come with
  it, or check `git status` before `git add -A`.
- **Ask before any call to hardware on the owner's network**, and before
  anything that needs real commands run on real hardware. State the
  switch and the exact commands. Tests never touch a switch.
- The owner runs hardware steps themselves (collector, terraform) and
  returns the output. From the bastion machine the situation may differ;
  still ask first.
- Do not tag or release unless asked.
- Passwords in the recorded dumps are disposable. RFC1918 addresses may
  stay in fixtures; domain names were scrubbed to `example.net`.

## What this is

A Terraform provider for Ruckus FastIron (ICX) switches, sibling of
`~/Documents/terraform-provider-aoss` (HPE AOS-S; **not needed to build**,
useful to read for patterns: its `AGENTS.md`, `internal/provider/`,
`internal/client/`). Plugin Framework, SSH via bowden
(`github.com/the-maldridge/bowden` v0.1.0, a normal go.mod requirement),
module `github.com/the-maldridge/terraform-provider-fastiron`, registry
name `the-maldridge/fastiron`, resource prefix `fastiron_`.
Target: ICX7150-C12-POE, FastIron 08.0.95rT211, L2 image (no `show ip
route`).

## Done (all on `master`)

| Segment | What |
|---|---|
| plan | `PLAN.md` (resource mapping of icx00, FastIron differences), `AGENTS.md` |
| scaffold | provider config (`host`, `username`, `password`, `enable_password`, `legacy_ssh` default true, `session_idle_timeout`, `save_config`; `FASTIRON_*` env vars), session lock/cache/idle, bowden platform |
| collector | `Collect`, `cmd/collect` (read-only, never `write memory`), README |
| ssh-legacy | `legacy_ssh` (ssh-rsa etc.) in provider and collector |
| fixture | `fixtures/fastiron_icx00/` recorded from icx00; `TestFixtureReplay` replays it under all chunkings |
| data-version | `fastiron_version` data source |
| hostname | `fastiron_hostname` (`hostname X`; delete is `no hostname`, read back) |
| port-ref | `unit/slot/port` parsing/formatting, `ParsePortList`/`FormatPortList`, `portType` set element type, `portSetAttribute` |
| vlan | `fastiron_vlan` (`vlan_id`, `name`, `tagged_ports`, `untagged_ports`); verified on icx00 |
| send-config-log | debug log of every config sent, password arguments redacted |
| serial-console | `serial_device`/`serial_baud` (provider), `FASTIRON_SERIAL_DEVICE` (collector): sessions over the console, with in-band login. Recorded as `fixtures/fastiron_icx00_console/` (domain and `show users` hash scrubbed). Fixed the user exec prompt matching `Invalid input ->` |
| interface | `fastiron_interface` (`port`, `name`, `enabled`, `dhcp_snooping_trust`); adopts the port, unset settings held at defaults, destroy resets them. Verified on icx00 (1/1/11) |
| dhcp-snooping | `fastiron_dhcp_snooping` (`vlans`), singleton; one VLAN per line, read back. `relay` (Option 82) not covered. Verified on icx00 |
| aaa | `fastiron_aaa` (`login`, `web_server` method lists, `login_privilege_mode`, `enable_console`), singleton; a changed list is written over the old one. `enable`/`snmp-server`/`dot1x` lists not managed. Verified on icx00 |
| management-services | `fastiron_management_services` (`telnet`, `http`, `https`), singleton; defaults are the firmware's, so destroy turns telnet and HTTP on. SSH not managed. Verified on icx00 |
| user | `fastiron_user` (`name`, sensitive `password_hash`, `privilege`), read from `show users`; refuses to remove the provider's own user. Verified on icx00 |
| manager | `fastiron_manager` (`enabled`, `registrar`, `registrar_host`, `port_list`), singleton; port list changes are wrapped in `manager disable`. Other `manager` lines not managed. Verified on icx00 |
| lag | `fastiron_lag` (`name`, `type`, `lag_id`, `ports`) and `fastiron_vlan`'s `tagged_lags`/`untagged_lags`; ports leaving a LAG stay disabled (warned). Verified on icx00 |
| igmp | `fastiron_igmp_snooping` per VLAN (`mode` passive/active, `version`); global `ip multicast` and other per-VLAN `multicast` lines not managed. Verified on icx00 |
| snmp | `fastiron_snmp_community` (`community` sensitive, `access`), one per community, random id, no import; the switch masks communities, so Read only checks some line with that access remains. Community redacted from logs and errors. Verified on icx00 |
| ntp | `fastiron_ntp` singleton (`timezone`, `summer_time`, `servers`); other lines of the `ntp` block left alone; an empty block is removed. Verified on icx00 |
| enable-password | `fastiron_enable_password` (`password_hash`, MD5-crypt), singleton; refuses a hash the provider's own `enable_password` does not match (md5-crypt checked locally). The switch prints only `.....`, so only presence is read. Provider setting `previous_enable_password` is tried once when `enable` refuses `enable_password`, so a change is one apply. Verified on icx00 |
| data-interfaces | `fastiron_interfaces` data source: ports from `show interfaces brief` (mgmt1 left out), names, `enabled` and LAG membership from the running config; LAGs. Verified on icx00 |
| spanning-tree | `fastiron_spanning_tree` per VLAN (`enabled`, `protocol`, `priority`, `port_priorities`) and three STP flags on `fastiron_interface`. `spanning-tree single` not supported. Verified on icx00 |
| management-vlan | `fastiron_management_vlan` (`vlan_id`); refuses a VLAN that does not exist; unmarks the old VLAN, then marks the new one; delete is `no management-vlan`, read back. Verified on icx00 over the console |

`make fmt vet test` passes (without `make`: `gofmt -l internal`, `go vet ./...`, `go test ./...`). `make docs` regenerates `docs/` (needs
`tfplugindocs` on PATH; do not hand-edit `docs/`).

## Next segments (see PLAN.md section 5)

21. `release-prep`: README, examples, docs, `CHANGELOG.md` `v0.1.0`.

Order and details, plus smaller additions (the switch's own IP, TFTP,
syslog) and the aoss resources not to port: PLAN.md section 5. These
come from a comparison with terraform-provider-aoss (public on GitHub as
the-maldridge/terraform-provider-aoss; not checked out on this machine).

Each needs: a parser plus `Build*Config` in `internal/client/`, a
resource following `resource_hostname.go` / `resource_vlan.go`, an
example in `examples/resources/fastiron_<name>/`, tests against the
fixture, a `halfread_test.go` case per running-config parser, `make
docs`, a `CHANGELOG.md` line, and registration in `provider.go` and
`TestProvider`. Test helpers: `apply_test.go` (`newTestServer`,
`fixtureSwitch`, `icx00Without`), `emulator_test.go` (an emulated switch
whose `emulate(f)` applies config lines to the running config; extend it
per resource; it models the refusals the owner reported).

## Things learned from the owner and the recordings

- Prompts are `SSH@icx00>` / `#` / `(config)#` / `(config-vlan-10)#` /
  `(config-if-e1000-1/1/1)#`; no trailing space. A login lands at `>`;
  `enable` needs no password on icx00 (`No password has been assigned
  yet...`); with one set it asks `Password:` (see enable password below). `skip-page-display` turns the pager off.
- Failure strings: `Invalid input ->`, `Incomplete command.`, `Error -`,
  and `are already a member of VLAN` (reported by the owner; text:
  `Port(s) ethe 1/1/1  are already a member of VLAN 999`).
- **A port cannot be made untagged in a second VLAN**; it must be dropped
  from the first. `BuildVLANConfig` therefore removes ports from the VLAN
  that holds them before an untagged add, so Terraform's ordering does
  not matter. A port may be tagged in many VLANs. VLAN 1 (default) lists
  no ports in the running config; its untagged ports are implicit.
- `no vlan N` asks no confirmation.
- The running config has runs of `!`, trailing spaces and DHCP-learned
  `... dynamic` lines; `configLines` cleans the first two, parsers must
  ignore the third.
- `show running-config` ranges never cross a module; `ParsePortList`
  refuses a cross-module range instead of guessing.
- Legacy SSH (ssh-rsa, SHA-1 kex, CBC) is required by the firmware.

## Verified on icx00 (2026-12-02, `fastiron_tf` tests 1-4)

Run from the bastion machine with the owner's permission, `save_config`
off; the running config was left identical to where it started.

- Test 1: a plan against the existing config shows no changes.
- Test 2: moving 1/1/4-5 from untagged in VLAN 10 to a new VLAN 40
  applies with both resources in parallel, no error.
- `vlan N name X` (no `by port`) renames an existing VLAN.
- Moving a port from tagged to untagged in the same VLAN
  (`no tagged` then `untagged`) works, and a port may be untagged in one
  VLAN and tagged in another (1/1/3: untagged 15, tagged 10).
- `no vlan N` asks no question.
- A port that leaves its untagged VLAN (by `no untagged` or `no vlan`)
  falls back to VLAN 1 by itself (PVID 1); adding it untagged elsewhere
  takes it out of VLAN 1 without a `no untagged` there.
- After each step a plan shows no changes.
- `show vlan N` for a missing VLAN: `Error - port-vlan 40 does not exist.`

Management VLAN, over the console (2026-12-02, with the owner's
permission; ended identical to the start):

- `management-vlan` in a second VLAN is refused:
  `ERROR: MANAGEMENT VLAN has been configured as 10` (now a failure
  string). The resource unmarks the old VLAN, then marks the new one.
- Marking prints `Out of band management interface untagged with VLAN
  10` / `Management VLAN Configured. Clearing IPv4 ARP, IPv6 Neighbor`.
- The DHCP address and gateway follow the management VLAN: with VLAN 10
  marked, 172.16.34.10 stopped answering (ping, SSH); only the console
  reached the switch. With none marked, it still answers, and the
  gateway shows as a global `ip default-gateway 172.16.34.1 dynamic`.
- `no management-vlan` asks nothing.

Interface, over SSH on 1/1/11 (2026-12-02; ended identical to the
start): the block prints ` port-name tf test` (spaces kept), ` disable`,
` dhcp snooping trust`, in that order; `port-name X` replaces a name;
`no port-name` (no argument), `enable` and `no dhcp snooping trust`
undo them, and the block disappears when empty. Speed, on the 10G
port 1/3/2: `speed-duplex 1000-full` prints as such and `show interfaces`
says `Configured speed 1Gbit`; `no speed-duplex 1000-full` returns it to
`optic-based` (the SFP+ default; copper defaults to `auto`; neither
prints a line). `speed-duplex ?` lists the same values on 1G and 10G
ports, so a port may still refuse one.

DHCP snooping, over SSH (2026-12-02; ended identical to the start):
`ip dhcp snooping vlan 1` turns the list into `ip dhcp snooping vlan 1
10 15 25` (one sorted line) and `show ip dhcp snooping vlan 1` says
`Enabled`; `no ip dhcp snooping vlan 1` takes it out. A VLAN that does
not exist (40) is accepted and listed. The CLI help says `vlan` takes
lists and `to` ranges; the only other option is `relay` (Option 82).

AAA, over SSH (2026-12-02; ended identical to the start; `enable aaa
console` never touched): a list line replaces the old list in place
(`aaa authentication web-server default radius local`); `no aaa
authentication web-server default radius local` removes it; a login
list of `local radius` keeps SSH logins working; with `aaa
authentication login privilege-mode` an SSH login lands at
`SSH@icx00#` and the provider skips `enable`. CLI help: methods are
`enable line local none radius tacacs tacacs+`; `aaa authentication`
also has `enable`, `snmp-server`, `dot1x` lists; `enable aaa ?` offers
only `console`. Aside: icx00's clock reads Jan 2025 (no NTP).

Management services, by hand on the console (2026-12-02; ended
identical to the start): only a non-default state prints. `telnet
server` removes `no telnet server` (default on); `no web-management
http` prints (default on); `web-management https` prints (default off),
and `no web-management https` says `Note: ip ssl client continues to be
in enabled mode if enabled` (not an error). `show telnet` gives `Telnet
server status`; there is no `show web-connection`. `ip ssh ?` offers
`disable`, which the provider must never send over SSH. Through the
provider over SSH: `no web-management http` + `web-management https`,
then back, each with a clean plan and a working SSH login after.

Users, by hand on the console (2026-12-02; ended identical to the
start; `super` never touched): `username ?` help shows only a cleartext
`password` (and `create-password`, also cleartext), but `username
tfprobe privilege 5 password 8 <openssl passwd -1 hash>` was taken
silently, `show users` listed the hash exactly as given with priv 5,
and an SSH login with the plaintext worked. The running config shows
`username tfprobe privilege 5 password .....` (privilege 0 is left
out, as for super). `no username tfprobe` asked nothing. Privilege
levels: 0 read-write, 4 port-config, 5 read-only, 6 cloud-user, 7
no-syslog-read. **Security:** the read-only user reached
`SSH@icx00#` with `enable` ("No password has been assigned yet..."):
with no enable password, privilege levels do not hold. Through the
provider over SSH: create (priv 5), then re-issuing the line with
privilege 4 and a new hash replaced both, then `no username tfprobe`;
each with a clean plan, the hash as set in `show users`, a working
login with the new password, and the hash only as `<redacted>` in the
debug log.

Manager, by hand on the console (2026-12-02; ended identical to the
start): the agent had registrar discovery on and retried resolving
`ruckuscontroller` every 5 minutes (retry ~800). `no manager
registrar` removes the line ("Switch registrar discovery feature is
disabled."); `manager registrar` restores it with the default host
`sw-registrar.ruckuswireless.com`; `manager registrar HOST` replaces the
line and prints the host. `manager disable` prints ("SZ Disable
Initiated..."), `no manager disable` removes it. `manager port-list`
in either form is refused unless disabled: "SZ is not in disabled state
so unable to configure" (now a failure string). While disabled, `no
manager port-list 987` removes the line (status then lists no port),
and `manager port-list 987 4443` prints as given. Through the provider
over SSH (twice): import with a clean plan; registrar host plus port
list 987 4443, then back, each with a clean plan. Each apply takes
about 73s: the switch holds `no manager disable` for 70s after a
port-list change (transcript: every other line answers in ~60ms). The
console hand run did not show it because 76s had passed between the
disable and the re-enable. bowden has no command timeout, so the wait
cannot fail an apply; it is bounded only by the context.

LAGs, by hand on the console (2026-12-02; ended identical to the
start): `lag NAME static|dynamic|keep-alive id N|auto` (name 1-64
chars) enters `(config-lag-NAME)#`; an empty LAG prints `lag tfprobe
static id 10` alone. `ports ethernet 1/1/9 ethernet 1/1/10` answers "LAG
tfprobe deployed successfully!" and prints ` ports ethe 1/1/9 to
1/1/10`; the members' VLAN membership moves to the LAG: ` untagged ethe
1/1/4 to 1/1/8 ethe 1/1/11 lag 10` (this broke the VLAN parser, which
now reads `lag N`). `no ports ...` answers "Success - Port 1/1/9 is
disabled automatically to avoid potential loop" per port and "LAG
tfprobe un-deployed successfully!"; the ports return to the VLAN,
disabled (an `interface ethernet` block with ` disable`). `no lag NAME
TYPE id N` on an empty LAG asks nothing. Dynamic LAGs print the same
(`show lag` adds the LACP key). `primary-port` and `deploy` are taken
but not in the help; not needed on 08.0.95. Owner's choices: LAG
membership as separate `tagged_lags`/`untagged_lags` sets; freed ports
are left disabled with a warning. Through the provider over SSH, on 1/1/9-10 (ended identical to the
start): a dynamic LAG with VLAN 10 `untagged_lags` and VLAN 25
`tagged_lags` referring to it (`tagged lag 10` taken); the LAG moved to
untagged VLAN 25 and back (`no untagged lag 10` frees it from the other
VLAN first, both ways); `no tagged lag 10`; then the LAG removed in the
same apply as VLAN 10's reference to it. Terraform deleted the LAG
before updating the VLAN: the switch put 1/1/9-10 back in VLAN 10
(disabled, with the warning) and the VLAN update's live diff then took
them out as configured, so either order converges. Two
`fastiron_interface` resources with `enabled = true` re-enabled them.
Each step ended with a clean plan. The first try failed in validation
("Value Conversion Error") because a set holding
`[fastiron_lag.x.lag_id]` is known while its element is not; fixed for
the LAG and port sets, with a test.

IGMP snooping, on icx00's console in VLAN 25 (Media, which has the
network's querier; owner's choice of VLAN; 2026-12-03; ended identical
to the start): snooping is off everywhere (`show ip multicast vlan 25`:
'global "ip multicast" or vlan "multicast" is not enabled'). Global
`ip multicast active|passive|version|...` exists (not touched). In a VLAN,
`multicast ?` offers active, passive, version, disable-igmp-snoop,
fast-leave-v2, router-port, static-group, tracking and more.
`multicast passive` prints as is; within a couple of minutes `show ip
multicast vlan 25` showed router port e1/3/1 and querier 192.0.2.1
(icx00 non-QR; no members on icx00's own ports, so 0 groups).
`multicast version 3` prints as is (show: "cfg V3"); `no multicast
version 3` removes it. `multicast active` replaced `multicast passive`
(one line); icx00 stayed non-querier, the other querier's address being
lower. `no multicast active` removed the mode but left `multicast
version 3`, which then needed its own `no`. Through the provider over SSH in VLAN 25
(ended identical to the start): create sent `multicast version 3` and
`multicast passive`; changing to active with no version sent `no
multicast version 3`, `no multicast passive`, `multicast active`;
destroy sent `no multicast active`. Each with a clean plan.

SNMP, on icx00's console (2026-12-03; ended identical to the start;
throwaway community): `snmp-server ?` offers community, contact,
location, host, user, view, group, enable (traps) and more; `show snmp
server` says Status Enabled with no community, contact or location.
`snmp-server community C ro` prints `snmp-server community ..... ro`,
and `show snmp server` shows `Community(ro): .....`: masked like the
enable password. The same string with `rw` adds a second line
(`..... rw`) rather than replacing it. `no snmp-server community C ?`
asks for ro|rw; `no ... rw` then `no ... ro` removed each line. Owner's
choice: one resource per community, read by presence only (not
`enable password-display`). Through the provider over SSH (ended identical to
the start; throwaway ro communities): two created (two masked lines,
clean plan); one replaced (`no ... ro` then `... ro`, the count checked
in between; clean plan); both destroyed. The logs showed only
`snmp-server community <redacted> ro`, and no community string appeared
in any log, apply or plan output.

NTP and clock, on icx00's console (2026-12-02; ended identical to the
start): `clock timezone ?` offers regions `us` (alaska ... samoa),
`europe` (bst cest cet eest eet gmt ist msd msk west wet), `australia`
(cst est wst) and `gmt` (gmt+00 ... gmt-12 with some :30 zones); the
running config prints the zone in its own case (`clock timezone us
Pacific`, `europe CET`, `gmt GMT-08`); `gmt gmt+00` is the default and
prints nothing; a new zone replaces the line; `no clock timezone us
pacific` removes it, bare `no clock timezone` is "Incomplete command.".
`clock summer-time` prints as is (`zone ...` variants exist, not
managed); `no clock summer-time` removes it. `ntp` enters
`(config-ntp)#` and leaves an empty `ntp` block behind; `server ?`
takes a domain name, IPv4 or IPv6 address, with `burst key maxpoll
minpoll version` options; it prints ` server 172.16.34.1` in the block;
`no server ...` removes it and `no ntp` removes the empty block. `show
ntp status`: server and client mode on by default, master off. The
gateway 172.16.34.1 answered (stratum 3) but in a minute the switch did
not sync (offset 21474836, unsynchronized; the clock reads Jan 2025).
Through the provider over SSH (ended identical to the start): create
sent the two clock lines and `ntp` / `server 172.16.34.1` / `exit`;
changing to `gmt gmt-08` and adding `pool.ntp.org` sent one timezone
line and one server (the name stays a name in the config; `show ntp
associations` shows the resolved address); destroy sent `clock timezone
gmt gmt+00`, `no clock summer-time`, both `no server` lines and `no
ntp`. Each with a clean plan. With the servers set the clock stepped
from January 2025 to the real time (Dec 2026) and kept it after the
destroy.

Enable password, on icx00's console and over SSH (2026-12-02; ended
identical to the start): `enable super-user-password ?` offers only
"ASCII string"; `enable` also has `port-config-password`,
`read-only-password` and `password-display md5-fmt` (not managed). With
a throwaway password set, the running config prints `enable
super-user-password .....` (the console echoes the password as it is
typed). Over SSH as super, `enable` asks `Password:`; the client with no
enable password failed in 2s with `Error - incorrect password.` and the
right one reached `SSH@icx00#` (both recorded as replay fixtures, the
secret as ""). `enable super-user-password 8 <openssl passwd -1 hash>`
is accepted and replaces the old password (the old one is refused).
`no enable super-user-password` takes no argument; afterwards `enable`
says "No password has been assigned yet..." again. Through the provider
over SSH (ended identical to the start): with no provider
`enable_password` the resource refused before sending anything; with it,
create sent `enable super-user-password 8 <redacted>` and the next
plan's new session got through `Password:`. **Found:** changing the
password failed, because the refresh before the update logged in with
the new password while the switch still had the old one (nothing
changed). Fixed with `previous_enable_password`: `enable` is sent again
on the same session with it (recorded, both the success and the
"refused both" failure, as replay fixtures). The change then applied in
one apply, the old password was refused afterwards, and plans were clean
with and without the previous password set. Destroy sent `no enable
super-user-password`; a provider still holding `enable_password` logs in
fine afterwards (no prompt, so nothing is sent). Hashes and passwords
appeared in no log or output.

Interfaces data source, on icx00 (2026-12-02; ended identical to the
start): `show interfaces brief` and `show interfaces brief wide` print
the same columns; the name column is cut and padded, so names come from
the running config. With 1/1/11 named and disabled and 1/1/9-10 in
static LAG 20 (through the provider): 1/1/11's Link reads `Disable`,
the Trunk column of the members reads `20`, the members show the LAG's
MAC, and an extra row `lg20` follows the data ports (skipped). The data
source read them all correctly. Data sources are read before resources
change, so in one apply they show the switch from before it. Destroying
the LAG left 1/1/9-10 disabled, as designed, with the warning; a
`fastiron_interface` with defaults re-enabled them.

Spanning tree, read-only and by hand on the console in a throwaway VLAN
4000 holding only 1/1/11 (2026-12-02; ended identical to the start):
icx00 runs 802.1D in every VLAN with no line in the running config
(`show span`: an instance per VLAN; VLAN 1's root is upstream through
1/3/1, icx00 is root of VLAN 10); 802.1w nowhere. `spanning-tree ?`
globally offers `single` and `path-cost-method`. In a VLAN: `spanning-tree
priority 4096` prints; `no spanning-tree` prints and `spanning-tree`
removes it again, dropping the priority; `spanning-tree 802-1w` prints,
with `spanning-tree 802-1w priority 8192` and `spanning-tree 802-1w ethe
1/1/11 priority 64`; the plain `spanning-tree ethernet 1/1/11 priority
64` prints nothing under 802.1w but prints `spanning-tree ethe 1/1/11
priority 64` under 802.1D, and its `no` form removes it; `no
spanning-tree 802-1w` returns to 802.1D and drops both priority lines.
On an interface: `spanning-tree root-protect`, `stp-bpdu-guard`,
`spanning-tree 802-1w admin-edge-port` each print and their `no` forms
remove them. Owner's choice: a per-VLAN resource. Through the provider
over SSH, on the same throwaway VLAN 4000 (ended identical to the
start): 802.1D priorities (show span: 1000 and port 40 hex); switching
to 802.1w drops the 802.1D priority lines (the provider sends the
802.1w ones again); `no spanning-tree 802-1w priority 4096` and `no
spanning-tree 802-1w ethe 1/1/11 priority 64` remove them; the three
interface flags on and off; destroy sends `spanning-tree`. **Refusal:**
`no spanning-tree` while 802.1w is on answers "Error - cannot disable
spanning-tree when IEEE 802-1w is enabled on vlan 4000." (caught; the
provider now sends `no spanning-tree 802-1w` first). Each step ended
with a clean plan.

The `show users` fixture held the real hash of `super`; history was
rewritten on 2026-12-02 to replace it with the scrubbed placeholder, and
`TestFixturesHoldNoHashes` now fails on any other crypt hash in
`fixtures/`. `show interfaces
ethernet` then says `is disabled` and `Port name is tf test`.

## Unverified (needs hardware, ask first)

- Adding a port to a VLAN it is already tagged in (assumed refused).
- Longest command line (code uses 200 chars); hostname length (63 is the
  DNS limit, not measured); VLAN name limit (32, documented).
- The enable password prompt text (`password:` guess).
- `hostname X` / `no hostname` behaviour and the post-delete prompt.
- `username X password 8 <hash>`.
- Interface: the port-name length limit (64 assumed).

## Hardware access from the bastion machine

icx00's console is on this machine at
`/dev/serial/by-id/usb-FTDI_FT232R_USB_UART_A9C6DNWS-if00-port0`, 9600
8N1, with the same credentials. `/tmp/fastiron_tf_console` is a copy of
the workspace using it (its own state file). The console asks
`Please Enter Login Name:` / `Please Enter Password:`, prompts are
`icx00>` (no `SSH@`), and after `logout` it prints `Press Enter key to
login`. Changes that may cut the network path (management VLAN) go
over the console.

`icx00` resolves on this network and its host key is in
`~/.ssh/known_hosts`. Credentials are in `ICX_USERNAME` and
`ICX_PASSWORD`. The Terraform workspace is `/tmp/fastiron_tf`; export
`TF_VAR_switch_host=icx00 TF_VAR_switch_user=$ICX_USERNAME
TF_VAR_switch_pass=$ICX_PASSWORD` and use its `run.sh`. Rebuild its
provider from `master` when the code changes:
`CGO_ENABLED=0 go build -trimpath -o /tmp/fastiron_tf/bin/terraform-provider-fastiron .`
Still ask the owner before each hardware step. The provider does not
log the config lines it sends, so check results with
`show running-config` afterwards.

## Environment needed

- Go 1.26.3 or newer (`go.mod`); `CGO_ENABLED=0` builds.
- Module dependencies: `go mod download` needs a Go proxy. Without
  internet, extract the `vendor/` directory bundled with the handoff
  into the repo root (it is not committed; add `/vendor/` to
  `.git/info/exclude`); Go then builds with `-mod=vendor` automatically.
- `tfplugindocs` and `terraform` on PATH for `make docs` and for
  `terraform validate` of the workspace.
- git identity configured (`user.name`, `user.email`).
