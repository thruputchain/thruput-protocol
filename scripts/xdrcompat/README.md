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
everything after it — including, in this schema, the multi-signature weight in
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
file). CI keeps exit 1 advisory but fails on exits 2 and 3.
Pull requests compare their merge base with the exact PR head. Pushes compare
the event's before/after commits; an initial push uses Git's empty tree so the
whole pushed history is represented.

## Gating

`rpc-gate.txt` at the repository root names the programs that must not change
incompatibly. One directive per line; `#` starts a comment:

```text
gate operator.x
retired 0x20000000 1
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
- `retired <program-number> <version-number>`: an interface version that was
  removed on purpose. The program number is hex (`0x20000000`) or decimal. It
  is a number, not a name, because two programs can share a short name. The R7
  "version removed" finding for it is dropped.

The tool reads `rpc-gate.txt` with git from both revisions, never from the
working directory. Gated files are the union of the base and head `gate` lines,
so a change cannot ungate a file by deleting `rpc-gate.txt` or its own `gate`
line; ungating takes a separate change that lands first. `retired` lines come
from the head only, so a change can retire a version it removes by adding the
`retired` line itself. A file missing at a revision contributes nothing, so
revisions without it stay fully advisory. Any other git failure is an error
(exit 2).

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

## Program digests

`program-digests.json` at the repository root records, per RPC procedure and
for three type groups, a SHA-256 of the shape that crosses the wire. Components
built on different protocol commits compare these to decide whether they
exchange identical XDR. Regenerate it after any change to a `.x` file or to
`syscalls.yaml`, from this directory:

```console
go run . digests --repo ../.. --out ../../program-digests.json
go run . digests --repo ../.. --check ../../program-digests.json
```

`--check` exits 0 when the file matches, 1 when it is stale, 2 on any error.
CI runs it. With neither flag the file is written to stdout.

The file is `{format, procedures[], syscalls, contractSpec, transactionHash}`.
`format` is `thruput-program-digests-v1`; changing how any digest is computed
is a new format. Each procedure entry has the decimal `program`, `version` and
`procedure` numbers, `programName`, `name` (both informational), and `digest`.
The three numbers are the unsigned 32-bit values on the wire, read with XDR's
radix rules: `0x` is hex, any other leading `0` is octal, so `0x8aa87aa6` is
`2326297254` and `010` is `8`. A number outside that range, or not a valid
literal, is exit 2.
Procedures are sorted by program, version, procedure. The input is the root
`*.x` files less the deprecated variants the checker already excludes, so a
program served only from an excluded file (Discovery v1) has no entry.

A shape never contains a type, field, enum case or constant name. It is built
from these forms, with children joined by `,`:

| Form | Meaning |
| --- | --- |
| `int`, `unsigned int`, `unsigned hyper`, `string`, `opaque`, `void`, ... | built-in, as spelled, except that `unsigned` is written `unsigned int` |
| `struct(a,b)` | fields in declaration order |
| `enum(0,1,5)` | case values as decimals, sorted numerically |
| `union(D;1=>a,2=>b,3=>b,default=>c)` | discriminant shape `D`, then one `label=>payload` pair per case label, sorted by label value as a signed integer, then `default` if present |
| `optional(x)`, `fixed[N](x)`, `var<N>(x)` | `*`, `[N]`, `<N>`; `N` is the evaluated decimal, empty for an unbounded `<>` |
| `recursive#k` | a reference back to an enclosing `struct(` or `union(` node, with `k` the number of `struct(` and `union(` nodes between them |

A type name is resolved where it is written: in the namespace of the
declaration or procedure that contains it, then in each enclosing namespace
out to the root. The first namespace that declares the name decides. If it
has more than one declaration of that name (`contract.x` declares an enum
`hogd.ContractType` and `contract_spec.x` a union of the same name), the one
in the file that holds the reference is taken. A name no enclosing namespace
declares may name the one declaration of that name in another namespace. Any
other case, including two candidates, is exit 2.

Typedefs are transparent. Constants and enum-case labels are resolved to
integers, so `0x10`, `16`, `1'6` and a constant naming any of them agree
(`'` is a digit separator, as in `2'000'000`). Anonymous inline structs,
unions and enums are rendered in place. If a base type does not resolve to
exactly one declaration, an enum value or array bound does not evaluate to an
integer, or a union label is not valid, generation fails with exit 2 instead
of embedding the name. A union label is looked up first among the cases of the
discriminant enum, so a constant of the same name elsewhere cannot capture
it; otherwise it must be a constant naming such a case, a constant, or a
numeric literal. `TRUE` and `FALSE` are the labels of a `bool` discriminant.
The discriminant may reach the enum or `bool` through typedefs, and the enum
may be the anonymous body of a typedef (`typedef enum { A = 0 } Kind;`). Two labels with one value are exit 2. Because each label is its own
pair, `case A: case B: void;` and separate `case A: void; case B: void;` arms
have one shape. A duplicate (program, version, procedure) number is also
exit 2.

Only named and inline structs and unions are targets of `recursive#k`, and
only they count towards `k`; they are the nodes that open with `struct(` or
`union(`. An inline body is its own target, so
`typedef struct { int v; T *next; } T;` has the shape of
`struct T { int v; T *next; };`, `struct(int,optional(recursive#0))`. A typedef on the cycle emits no node, so it is expanded again until
the cycle reaches the struct or union that closes it. Adding or removing a
typedef on a cycle therefore changes nothing, while pointing at a different
struct does. A cycle made of typedefs alone has no such node and is exit 2.

- `procedures[].digest` is SHA-256 of `args + "\x00" + ret`, with `args` the
  argument shapes joined by `,` in declaration order and `void` arguments
  dropped.
- `transactionHash` is SHA-256 of the shape of `hogd.Transaction`.
- `contractSpec` is SHA-256 of the shapes of every type declared in
  `contract_spec.x`, sorted as text and joined by `\n`. Each declaration is
  hashed as itself, even when another file declares a type of the same
  qualified name.
- `syscalls` is SHA-256 of the compact JSON encoding of
  `{apiVersion, inputCount, implicitErrors, typeMappings[], syscalls[]}`
  built from `syscalls.yaml`, with keys in that order. Covered:
  `syscall_api_version` as `{major, minor}`, because the host admits an RV32
  artifact by that version, so a bump changes what it accepts even when no
  layout moves (a missing `syscall_api_version` is exit 2);
  `syscall_input_count`;
  `implicitErrors`, the result codes every syscall can return without
  listing them, as `{success, fault, noSyscall, readOnlyFrame}` holding the
  numeric values of `kSyscallErrorCodeNone`, `kSyscallErrorCodeFault`,
  `kSyscallErrorCodeNoSyscall` and `kSyscallErrorCodeInvalidSyscallInput`
  (returned by a non-read-only syscall called from a read-only frame); each
  type mapping as `{shape, primitiveType}` sorted; each syscall's `number`,
  `returns` (default true), `readOnly`, and `errors` (the numeric values of
  its `SyscallErrorCode` codes, sorted); and each input and output as
  `{shape, spanArgument, optional, mode}` in order. `mode` is how the
  argument crosses the boundary, decided as hogd's
  `syscall_spec/gen_syscalls.py` does: `span` for a span argument, `value`
  for a non-optional input whose `typename`, as written, is the `base_name`
  of a type mapping with `primitive_type: true`, and `reference` otherwise
  (every output, every optional argument). So swapping an input between two
  types of one layout, of which only one is mapped as primitive, changes the
  digest. The four implicit codes are found by those case names; a missing
  one is exit 2. A `shape` for a C scalar is its XDR built-in where one
  exists (`int32_t` is `int`, `uint32_t` is `unsigned int`, `int64_t` is
  `hyper`, `uint64_t` is `unsigned hyper`) and the name as written for the
  rest (`uint8_t`, `int128_t`, `bool`, ...), so `uint32_t` and a typedef of
  `unsigned int` hash alike and only `mode` tells a by-value input from a
  by-reference one; otherwise the digest shape of the declaration the type name
  resolves to from the root namespace (a leading `generated::` is
  dropped), so changing an argument
  type's layout changes the digest and renaming it does not. A type name that
  does not resolve, an unknown key in the file, a duplicate syscall `number`
  and a duplicate `base_name` are exit 2. Excluded:
  `experimental`, `dot_zero_type`, `rust_name`, every `name` and
  `description`, and `since_minor`; editing them changes nothing. Syscalls are
  sorted by number.
- `transactionHash` and `syscalls` find their types by the names
  `hogd.Transaction` and `hogd.SyscallErrorCode`, and the implicit result
  codes by their case names, so renaming any of them fails generation
  (exit 2) rather than being free.
