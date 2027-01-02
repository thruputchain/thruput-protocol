# xdrcompat

`xdrcompat` compares two protocol repository revisions and reports XDR changes
that can silently break peers. XDR has no field tags and is not self-describing,
so the checker resolves named declarations to their encoded wire layouts rather
than treating unchanged declaration text as proof of compatibility.

It detects:

- changed procedure argument and return layouts under an existing procedure
  number, including pointers, fixed/variable arrays, bounds, typedef chains,
  constants, structs, enums, and unions;
- removed or reused procedure numbers, removed versions/programs, and program
  renumbering;
- changed struct field layouts, typedef layouts, enum values (including values
  supplied by constants), and union discriminants/case values/arm/default
  payloads;
- new owners joining an already-used program number. Existing collisions are
  grandfathered only for their exact owner set.

## Why there is no R5

R5 required every union crossing a service boundary to carry a `default:` arm,
so that an old peer could decode and report rather than fail to parse. It was
withdrawn: the remedy causes the failure it claims to prevent.

A `default: void` arm decodes **zero bytes**. When a peer meets a discriminant
added after it was built, it consumes the discriminant, matches the default,
consumes nothing more, and then reads every following field out of the sender's
arm payload. For a union embedded in a larger message that silently corrupts
everything after it, including, in this schema, the multi-signature weight in
`address_auth.x:PublicKeyConfig`. Without the default the same message is a
clean decode error, which is the correct outcome. XDR cannot skip an unknown
arm; that is the premise the whole tool rests on, and R5 contradicted it.

Unknown discriminants are what the ONC version mechanism is for. Adding a
`default:` arm remains a reportable layout change like any other, and removing
one still breaks peers that relied on it.

The hazard R5 was groping at is real but differential, and belongs in a rule
that fires when an enum **gains** a case that some reachable union switching on
it has no arm for. That check is sound and its remedy is correct. It is not
implemented.

Arm declaration order is ignored when union case values and payloads are
unchanged. Namespace identity and source paths are retained to prevent
same-short-name declarations from hiding each other, while a namespace rename
alone is not reported as a wire change. Ambiguous duplicate declarations,
program identities, version numbers, and procedure numbers are parse errors;
the sanctioned same-program/same-number declarations in separate files may
contribute distinct versions.

## Coverage boundary

The loader examines only `.x` files at the protocol repository root. Nested
tool fixtures and other non-production files are excluded, and so are
`discovery_deprecated.x` and `multiplex_deprecated.x`: `discovery.x` and
`multiplex.x` redeclare their names, which the parser rejects as ambiguous, so
the deprecated files are not checked for wire compatibility. They are not
checked for program-number collisions either: a gated program that reuses a
number owned by an excluded file is not reported. The parser covers
the XDR syntax used by this repository, including its anonymous inline
aggregates; it is not a general-purpose implementation of every rpcgen dialect
or preprocessor. The checker evaluates schema-level wire compatibility. It
does not prove application semantics, runtime dispatch behaviour, generated
binding compatibility, or whether a removed type is still used outside the
program declarations present here. Source paths are reported; line numbers are
not currently tracked.

The tool exits 0 when clean, 1 for advisory findings only, 3 when any finding
is gated, and 2 when it cannot load or parse either revision (or read the gate
file or `wire-limits.txt`). CI keeps exit 1 advisory but fails on exits 2 and 3.
Pull requests compare their merge base with the exact PR head. Pushes compare
the event's before/after commits; an initial push uses Git's empty tree so the
whole pushed history is represented.

## Gating

`rpc-gate.txt` at the repository root names the programs that must not change
incompatibly. One directive per line; `#` starts a comment:

```text
gate operator.x
gate program 0x4321aaaa
retired 0x20000000 1 # no supported release calls it
allow-versions 0x20000000 3 # v1 stays until the v0.2 clients are gone
```

- `gate <file.x>`: a finding is gated when that file is its base or head
  source. A finding about a whole program (collision, renumber, deletion)
  involves every file that declares it. A program-number collision is gated
  when any owner is a gated file, even if the colliding program is in an
  ungated file. A gated file that exists at neither revision prints a warning
  on stderr (a typo guard, not an error). Gated findings print
  with a `[gated] ` prefix and make the tool exit 3. All other findings stay
  advisory (exit 1). Enums in a gated file are closed: a case added to an
  existing enum is a gated R4 finding. In other files an added case is not a
  finding.
- `gate program <program-number>`: gates one program without gating the other
  programs in its file. Findings that carry that number are gated, including a
  renumbering to or from it. A number that neither revision declares prints a
  warning on stderr.
- Enums that a gated program reaches through its arguments and results are
  closed too, wherever they are declared. Adding, removing, or renumbering a
  case of one is a gated R4 finding. So is a procedure that keeps its number
  but accepts or returns different enum values in any field, for example because
  its result changed to another enum.
- `retired <program-number> <version-number> # <reason>`: an interface version
  that was removed on purpose. The reason is required. The program number is
  hex (`0x20000000`) or decimal. It is a number, not a name, because two
  programs can share a short name. The R7 "version removed" finding for that
  version is dropped; deleting the whole program is still reported. A retired
  number stays reserved: declaring it again, or deleting its `retired` line,
  is a gated R10 finding. So is retiring a version that was never issued,
  including any version of a program that the same change adds.
- `allow-versions <program-number> <max> # <reason>`: a gated program may
  declare at most two versions at once (N and N+1). More is a gated R9 finding
  unless this line raises the limit. The reason is required. The versions a
  gated program declares must be adjacent; a gap is a gated R9 finding. A
  program stays gated for a change that moves it out of a gated file.
- A gated program may not drop its newest version and keep an older one. The
  dropped number is reserved, so the next version would not be adjacent. This is
  a gated R9 finding.
- A gated program must keep at least one version it had at the base. Replacing
  every version in one change is a gated R9 finding, even when the old ones are
  `retired`: a peer built before the change and one built after it could not
  talk. Add the new version first and retire the old one later. The tool
  compares two revisions and does not know about releases, so reviewers check
  that a release went out between the two changes.

The tool reads `rpc-gate.txt` with git from both revisions, never from the
working directory. Gated files are the union of the base and head `gate` lines,
so a change cannot ungate a file by deleting `rpc-gate.txt` or its own `gate`
line; ungating takes a separate change that lands first. The `retired` lines
that excuse a removal come from the head only, so a change can retire a version
it removes by adding the `retired` line itself. The base's `retired` lines are
read to keep their numbers reserved. A file missing at a revision contributes nothing, so
revisions without it stay fully advisory. Any other git failure is an error
(exit 2).

## Untrusted surface

R1-R8 compare two revisions. The U rules read the head alone. Every
variable-length declaration that untrusted input reaches must have a bound,
and no type it reaches may be recursive. A decoder allocates whatever length
an unbounded `<>` claims, and recurses as deep as a recursive value nests.
On input from peers and clients, either one can crash the receiver.

**The surface** is everything reachable from:

- the arguments and results of every procedure of every program, unless the
  program, or that one argument or result, is declared `trusted`. A new
  program is on the surface until someone decides otherwise;
- every struct, union or typedef marked `#[rust(untrusted)]`, or holding a
  field or arm so marked. These are types decoded from untrusted bytes, some
  outside any procedure (a multiplex message, a slot message);
- every `root` in `wire-limits.txt`.

**The rules:**

- **U1**: a `<>` with no bound, or with a bound of at least 2^32-1, on the
  surface. The finding names the declaration and says how untrusted input
  reaches it. Remedy: a bound that the largest valid message fits.
- **U2**: a recursive type on the surface: a struct, union or typedef that
  reaches itself, directly or through other types, by value, array or
  pointer. Remedy: fixed nesting, or a pre-order list with counts, as in
  #319.
- **U3**: an exemption in `wire-limits.txt` that holds nothing: its
  declaration is bounded or gone, its cycle is broken, its program or
  procedure is gone, or its root names no type. A `trusted` argument or
  result of a program that is itself trusted also holds nothing.

**`wire-limits.txt`** at the repository root holds one directive per line,
each with a reason. A directive without one is a load error (exit 2).

```text
trusted 0x7ee79998 # scheduler <-> DB, localhost only
trusted hogd.Svc.Svc1.svc_call.result # only our own daemon replies
root hogd.Frame # decoded from stream frames
unbounded hogd.ContractBlob.data # contract code; kDefaultMaxContractSizeBytes is checked after decode
recursive hogd.Expr # bounded by kMaxExprDepth before decode
```

- Declarations are named where they are declared:
  - `<type>.<field>` for a struct field or union arm;
  - `<typedef>` for a typedef;
  - `<program>.<version>.<procedure>.arg<N>` or `.result` for a procedure.

  Types are qualified by namespace (`hogd.SlotMessage`). U1 findings print
  the name to use.
- `trusted` takes a program number, which trusts both directions of every
  procedure, or one procedure's `.arg<N>` or `.result`, which trusts only
  what that side sends: a result is what the server sends the client. Trust
  the narrowest one that holds. A type the trusted side shares with an
  untrusted one stays on the surface.
- A `recursive` exemption must name every type in the cycle. A type that
  joins an exempted cycle is a new finding.

**What makes these rules hard to dodge.** The tool reads `wire-limits.txt`
from both revisions with git:

- **An exemption needs a change of its own.** An exemption (`trusted`,
  `unbounded`, `recursive`) holds only when both the base and the head list
  it. The change that adds an unbounded declaration cannot also exempt it:
  the exemption lands first, on its own, and is reviewed as such. A change can
  delete an exemption, and then the declaration must be bounded in the same
  change.
- **Removing a root needs a change of its own.** A root holds when either
  revision lists it, so a change can add a root but cannot drop one.
- **A fix has to delete its exemption.** A change that bounds or removes an
  exempted declaration must also delete its line: a U3 finding, gated. A stale
  line left in place would silently exempt a later regression. A line that
  was already stale before the change is reported but not gated, so it does
  not block unrelated work.
- **The findings fail CI.** Once the base has `wire-limits.txt`, every U
  finding is gated (exit 3), whatever file it is in. Until then the head's
  file holds and the findings are advisory, which is how the file was
  introduced.

The file starts with every unbounded declaration and recursive type on the
surface when the rules arrived, under "predates the U rules". That section is
the work list: bound a declaration and delete its line. Nothing should be
added to it.

## Reporting

Advisory findings leave the job green, so the report has to travel to the
reviewer rather than wait to be found. Gated findings fail the job; the same
report explains why. Every pull request run publishes the
same report three ways:

- a **pull request comment**, upserted through the `<!-- xdrcompat-report -->`
  marker so repeated pushes edit one comment in place instead of stacking;
- **annotations** on the Files changed tab, anchored to each finding's source
  file: gated findings are errors and come first, advisory ones are warnings.
  They are capped at the ten GitHub renders per step with a notice naming
  how many were withheld; and
- the **job summary**, which carries the full untruncated report.

The comment needs `pull-requests: write` and a writable `GH_TOKEN`. The
workflow deliberately leaves `GH_TOKEN` unset for fork pull requests, whose
token is read-only, and the wrapper then skips the comment. Where the comment
is attempted and fails, that is an operational failure and the step fails: a
report nobody receives is the same as no checker at all, which is also why
`continue-on-error` is never used here.

The module lives here rather than at the repository root because the existing
workflow creates a temporary root module to vet generated Go code.

Run locally from this directory:

```console
go test ./...
go vet ./...
go run . --repo ../.. --base BASE --head HEAD
```

`--annotate` adds the GitHub workflow-command annotations on stderr, keeping
stdout as the plain report; `ci-wrapper.sh` passes it and CI consumes both.
