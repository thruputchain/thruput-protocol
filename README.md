# Protocol

XDR protocol files and other common definitions that must be shared between languages.

## Contents

- `*.x`: XDR types and RPC programs (RFC 4506 and RFC 5531).
- `syscalls.yaml`: the contract syscall interface. `generate_syscalls_doc.py`
  validates it and renders `syscalls_docs.json` and the per-syscall reference,
  `syscalls_generated.md`, from it. Both outputs are gitignored; run
  `python3 generate_syscalls_doc.py` to produce them. CI runs it to validate
  `syscalls.yaml`.
  It carries the syscall API version; `scripts/syscallcompat.py` checks a change
  against the versioning rules stated at the top of the file, and CI runs it
  against the base revision.
- `syscalls.md`: conventions that hold across all syscalls. The generator puts
  them at the head of `syscalls_generated.md`.
- `docs/rpc-conventions.md`: the rule for RPC programs: the program-number
  registry, versioning, client negotiation, and the gate. `rpc-gate.txt` lists
  the gated programs.
- `wire-limits.txt`: the exemptions from the rule that untrusted input reaches
  only bounded, non-recursive types (the U rules in
  `scripts/xdrcompat/README.md`), with the declarations still to be bounded.
- `schemas/health-v1.json`: JSON Schema for the HTTP `/health` response.

## Usage

Include as a submodule in other repositories. hogd does, as do
thruput-protocol-rs, thruput-protocol-go and thruput-protocol-ts, which generate
bindings from it. Every push to `main` dispatches their auto-update workflows
(`.github/workflows/notify-protocol-rs.yml`).

## Formatting

`./scripts/xdrformat` reindents every tracked `.x` file with
`thruput-xdr-fmt`, which the `thruput-xdr-codegen` crate (from
[xdrs](https://github.com/thruputchain/xdrs)) installs.
`./scripts/xdrformat --install` installs it with cargo, at the version the
script names. CI installs it the same way, and the script warns when it
formats with another version.

`./scripts/xdrformat --check` changes nothing, names each file that is not
formatted, and fails if there are any; CI runs it.

The Emacs mode that `thruput-xdr-fmt` takes its rules from is still in
`scripts/`, for editing `.x` files in Emacs: `xdr-mode.el`, and `reindent.el`,
which reindents files in batch mode
(`emacs -Q --batch -l scripts/reindent -- FILE...`). Neither
`scripts/xdrformat` nor CI uses them.

## Checks

CI also compiles the `.x` files with goxdr, lints `syscalls.yaml`, and runs
`scripts/xdrcompat`, which compares a change with its base and comments on the
pull request with any wire-compatibility violation. That check is advisory,
except for the programs listed in `rpc-gate.txt`: a finding in a gated file
blocks CI. It also blocks any unbounded `<>` or recursive type that
untrusted input reaches, unless `wire-limits.txt` exempts it, and an
exemption has to land in a change of its own. See
`scripts/xdrcompat/README.md` for its rules and `docs/rpc-conventions.md` for
the gate.
