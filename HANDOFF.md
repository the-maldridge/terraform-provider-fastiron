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
| vlan | `fastiron_vlan` (`vlan_id`, `name`, `tagged_ports`, `untagged_ports`) |

`make fmt vet test` passes. `make docs` regenerates `docs/` (needs
`tfplugindocs` on PATH; do not hand-edit `docs/`).

## Next segments (see PLAN.md section 5)

7. `management-vlan`: singleton pointing at a VLAN id. The VLAN parser
   already reads `management-vlan` into `VLANConfig.Management`. The
   `default-gateway ... dynamic` line inside the block is DHCP-learned;
   ignore it.
8. `interface`: `fastiron_interface`, start with `dhcp snooping trust`.
9. `dhcp-snooping`: `ip dhcp snooping vlan 10 15 25`. `show ip dhcp
   snooping vlan N` is recorded (trusted/untrusted ports).
10. `aaa` (`aaa authentication web-server|login default local`,
    `enable aaa console`).
11. `management-services` (`no telnet server`).
12. `user`: `show running-config` masks the hash (`password .....`);
    **`show users` prints it**. Design: `password_hash` attribute, read
    from `show users`. Whether the switch accepts `username X password 8
    <hash>` is **unverified**.
13. `manager` (`manager registrar`, `manager port-list 987`).
14. `release-prep`: README, examples, docs, `CHANGELOG.md` `v0.1.0`.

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
  yet...`). `skip-page-display` turns the pager off.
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

## Unverified (needs hardware, ask first)

- `vlan N name X` (no `by port`) renaming an existing VLAN.
- A port falling back to VLAN 1 by itself when it leaves its untagged
  VLAN (assumed; the emulator models it).
- Adding a port to a VLAN it is already tagged in (assumed refused).
- Longest command line (code uses 200 chars); hostname length (63 is the
  DNS limit, not measured); VLAN name limit (32, documented).
- The enable password prompt text (`password:` guess).
- `hostname X` / `no hostname` behaviour and the post-delete prompt.
- `username X password 8 <hash>`.

## Pending from the owner

The owner has a Terraform workspace (`fastiron_tf`, built from
`master` at commit `faf3cec`, with a README of four tests) and will run
it against the lab switch, returning terminal output, before/after
`show running-config` and `show vlan` diffs. Expect results to settle the
unverified VLAN items above. Rebuild the workspace's provider binary from
`master` if the code changed:
`CGO_ENABLED=0 go build -trimpath -o fastiron_tf/bin/terraform-provider-fastiron .`

## Environment needed

- Go 1.26.3 or newer (`go.mod`); `CGO_ENABLED=0` builds.
- Module dependencies: `go mod download` needs a Go proxy. Without
  internet, extract the `vendor/` directory bundled with the handoff
  into the repo root (it is not committed; add `/vendor/` to
  `.git/info/exclude`); Go then builds with `-mod=vendor` automatically.
- `tfplugindocs` and `terraform` on PATH for `make docs` and for
  `terraform validate` of the workspace.
- git identity configured (`user.name`, `user.email`).
