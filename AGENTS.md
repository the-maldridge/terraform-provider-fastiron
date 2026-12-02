# AGENTS.md

Guidance for coding agents. Read `PLAN.md` for scope and the segment list.
This is a sibling of `~/Documents/terraform-provider-aoss`; follow its
`AGENTS.md` for architecture (bowden session, global switch lock, show
cache, TextFSM/regex parsers, replay-based tests) unless `PLAN.md` says
otherwise.

## Git workflow

- Branch: `master`. History is a straight line. Never make a merge
  commit; only fast-forward (`git merge --ff-only`). The repo is
  configured with `merge.ff = only` and `pull.ff = only`.
- Work on a feature branch per scoped segment (see `PLAN.md` section 5),
  rebase onto `master` if it moved, then fast-forward `master`.
- Commit messages are short and imperative.
- **Never commit `icx00`.** It is the owner's real switch config, excluded
  through `.git/info/exclude`. Fixtures committed to the repo must have
  password hashes and any other secrets replaced.
- Do not tag or release unless asked.

## Hardware

Ask permission before any call to hardware on the owner's network, and
before anything that needs real commands run on real hardware to test.
Say which switch and exactly which commands. Tests must run without a
switch.
