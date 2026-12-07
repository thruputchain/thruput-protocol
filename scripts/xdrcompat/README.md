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
  existing enum is a gated R4 finding. An added case is reported only for a closed enum.
- `gate-proc <program-number> <version-number> <procedure-number>` gates
  findings affecting this procedure, including signature changes, renames
  and removal. Enums reachable from its arguments or result in either revision
  are closed, including those declared in other files. The program number accepts hex or decimal. The version and
  procedure numbers are decimal. Both revisions contribute procedure gates.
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
exchange identical XDR. Regenerate it after any change to a `.x` file, to
`syscalls.yaml` or to `digest-annotations.txt`, from this directory:

```console
go run . digests --repo ../.. --out ../../program-digests.json
go run . digests --repo ../.. --check ../../program-digests.json
```

`--check` exits 0 when the file matches, 1 when it is stale, 2 on any error.
CI runs it. With neither flag the file is written to stdout. The command
takes no positional arguments; one is exit 2, because the flag parser stops
at it and would otherwise leave a later `--check` unread. A flag given an
empty path (`--check ""`, `--out=`) is exit 2, not taken as absent, so it
cannot pass by checking nothing.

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

A shape never contains a type, field, enum case or constant name. A digest
therefore cannot tell a rename from an exchange of meaning: swapping the
values of two cases of one enum, or the order of two fields of one type,
changes nothing, as renaming them would. A shape is built from these forms,
with children joined by `,`:

| Form | Meaning |
| --- | --- |
| `int`, `unsigned int`, `unsigned hyper`, `string`, `opaque`, `void`, ... | built-in, as spelled, except that `unsigned` is written `unsigned int` |
| `struct(a,b)` | fields in declaration order |
| `enum(0,1,5)` | case values as decimals, sorted numerically |
| `union(D;1=>a,2=>b,3=>b,default=>c)` | discriminant shape `D`, then one `label=>payload` pair per case label, sorted by label value as a signed integer, then `default` if present |
| `optional(x)`, `fixed[N](x)`, `var<N>(x)` | `*`, `[N]`, `<N>`; `N` is the evaluated decimal. `<>` means the XDR maximum, 4294967295, so `<>` and any spelling of `<0xffffffff>` both give an empty `N`. A bound outside 0..4294967295 is exit 2 |
| `x` `carrying(one,y)`, `x` `carrying(many,y)` | written directly after the shape `x` of an opaque field or span that `digest-annotations.txt` lists, with `y` the shape of the type its bytes encode, once or back to back (see Opaque payloads) |
| `x` `flags(enum(...))` | written directly after the shape `x` of an integer typedef that `digest-annotations.txt` lists as a bitset, with the values of its flag enum (see Bitsets) |
| `x` `codes(enum(...),...)` | written directly after the shape `x` of an integer field that `digest-annotations.txt` lists as holding enum cases, with the shapes of its enums sorted as text (see Enum-valued integers) |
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
integers, so `0x10`, `020`, `16`, `1'6` and a constant naming any of them
agree. An integer literal is read with XDR's radix rules: an optional `-`,
then `0x` hex, any other leading `0` octal, else decimal, with `'` as a digit
separator between digits (`2'000'000`); `0b`, `0o` and `_` are not XDR and are
exit 2. A constant name is resolved like a type name, from the namespace where
it is written out to the root, then as the one constant of that name in
another namespace; two candidates are exit 2. A constant that names another
constant (`const N = BASE;`) is followed hop by hop, each hop resolved where
the constant holding it is declared, so a root `N = BASE` means the root
`BASE` even when used inside a namespace that declares its own `BASE`. A
member of a named enum is an integer constant too, as XDR makes it, so
`enum Size { LIMIT = 16 }; typedef opaque Bytes[LIMIT];` is `fixed[16](opaque)`
and an enum value may name a member. A member is looked up with the constants
in each namespace: a constant and a member of one name in one namespace, or two
members elsewhere, are exit 2. Members of anonymous enums are not looked up,
so a name that only such a member declares is exit 2. A union label has its
own rule (see below). A cycle of constants or members is exit 2.
Anonymous inline structs,
unions and enums are rendered in place. If a base type does not resolve to
exactly one declaration, an enum value or array bound does not evaluate to an
integer, or a union label is not valid, generation fails with exit 2 instead
of embedding the name. A union label is looked up first among the cases of the
discriminant enum, so a constant of the same name elsewhere cannot capture
it. Otherwise it is followed through constant aliases, each hop resolved
where the constant holding it is declared: first among the constants and
named-enum members visible there (that namespace out to the root), then
among the cases of the discriminant enum, and only then in another
namespace. So `namespace api { enum E { OK = 0 }; const SUCCESS = OK; }`
makes `case SUCCESS` the case `OK`, even when another namespace declares
`const OK = 7`. The chain must end at a case of the discriminant enum, at
`TRUE` or `FALSE` for a `bool` discriminant, or at a numeric literal. Ending
at a member of another enum, or at any enum member under an integer
discriminant, is exit 2, as are two candidates at one hop. `TRUE` and `FALSE` are the labels of a `bool` discriminant.
The discriminant may reach the enum or `bool` through any number of typedefs, and the enum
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
A struct or union reached through a typedef that `digest-annotations.txt` lists
is a different node from the same declaration reached with other payloads
(see Opaque payloads), so it is `recursive#k` only when it comes back with the
same payloads: when `Outer`'s bytes carry `Inner` and `Inner`'s carry
`Record`, both typedefs of one container, `Record`'s shape is written out.

- `procedures[].digest` is SHA-256 of `args + "\x00" + ret`, with `args` the
  argument shapes joined by `,` in declaration order and `void` arguments
  dropped.
- `transactionHash` is SHA-256 of the shapes of the types the bundled CLI
  hashes or signs outside any procedure call, joined by `\n` in this order:
  - `hogd.Transaction`: the transaction hash is SHA-256 of its XDR, and the
    signature covers it. It contains `Contract`, hashed for a contract hash,
    and `PubkeyAccountPreimage`, hashed for a pubkey-account address.
  - `hogd.DomainSeparator`: the prefix of the signature preimage and of the
    public-key and pubkey-account hashes.
  - `hogd.NetworkHash`: the signature preimage is
    `cxs(DomainSeparator) || NetworkHash || xdr(Transaction)`.
  - `hogd.PublicKey`: a key is named by
    `sha256(cxs(DomainSeparator) || cxs(PublicKey))`.
  - `hogd.ContractDeploymentHashPreimage`: a deployed address is SHA-256 of
    its XDR.

  So a change to any of them changes the digest, even though no procedure
  and no field of `Transaction` reaches the last four. The separator strings
  (`"Transaction"`, `"PublicKey"`, ...) and the order in which a preimage is
  put together are code, not XDR, and are not covered.
- `contractSpec` is SHA-256 of `spec + "\x00" + wrapper`. `spec` is the
  shapes of every type declared in `contract_spec.x`, sorted as text and
  joined by `\n`; each declaration is hashed as itself, even when another
  file declares a type of the same qualified name. `wrapper` is what a
  reader goes through in `contract.x` to reach the spec in an RV32 artifact,
  joined by `\n` in this order:
  - `kind=N`, with `N` the value of `kRv32ExtensionContractSpec` in the enum
    `hogd.Rv32ArtifactExtensionKind`. Only that value is hashed, so adding a
    sibling kind changes nothing, and moving the spec's kind does.
  - The shape of the typedef `hogd.Rv32ArtifactExtensions` (the extension
    list).
  - The shape of the struct `hogd.Rv32ContractSpecExtension`, whose `spec`
    field `digest-annotations.txt` lists as carrying the spec.
  - `schemaVersion=N`, with `N` the value of the constant
    `hogd.kRv32ContractSpecSchemaVersion`, the one `schema_version` a reader
    accepts. A new schema with the same layout still changes what a reader
    admits, so bumping the constant alone changes the digest.

  So a change to the extension framing, to the spec extension, to the spec's
  kind value or to the schema version alone changes the digest. The artifact
  header before the extension list is not XDR and is not covered.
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
  `unsigned int` that is not a listed bitset hash alike and only `mode`
  tells a by-value input from a by-reference one; otherwise the digest shape of the declaration the type name
  resolves to from namespace `hogd`, where hogd's generated syscall code
  writes it, then the root (a leading `generated::` is dropped), so a root
  type of the same name cannot capture it, changing an argument type's layout
  changes the digest, and renaming it does not. A span argument may have no
  `typename`; its `shape` is then empty, followed by `carrying(...)` when
  `digest-annotations.txt` lists it. A type name that does not resolve, a
  non-span argument with no `typename`, an unknown key in the file, a second
  YAML document, a duplicate syscall `number` and a duplicate `base_name` are
  exit 2. Excluded:
  `experimental`, `dot_zero_type`, `rust_name`, every `name` and
  `description`, and `since_minor`; editing them changes nothing. Syscalls are
  sorted by number.
- `transactionHash`, `syscalls` and `contractSpec` find their types by the
  five names listed for `transactionHash`, `hogd.SyscallErrorCode`, the enum,
  typedef, struct, case and constant named above, and the implicit result codes by
  their case names, so renaming any of them, or declaring a wrapper type as
  another kind, fails generation (exit 2) rather than being free.

### Opaque payloads

A shape shows only that a field is opaque bytes, so it cannot show that the
bytes are the XDR of another type, as `ParallelBatch.xdr` holds encoded
`SignedTransaction`s. `digest-annotations.txt` at the repository root lists such
fields and syscall span arguments, one per line (`#` starts a comment; the
file also holds the `bitset` and `codes` entries described below):

```text
field <Owner>.<field> <InnerType> one|many
span <Syscall>.<argument> <InnerType> one|many
```

- `<Owner>` and `<InnerType>` are qualified names that must each name exactly
  one declaration. `<Owner>` is a struct, a union (the field is an arm or the
  default), or a typedef that names a struct or union directly. A typedef entry
  applies only where the struct or union is reached through that typedef, so
  `ParallelSignedTransactionBatch` and `ParallelSignedTransactionHashBatch`
  each say what the shared `ParallelBatch.xdr` carries under their name. A
  field listed both directly and through a typedef is exit 2.
- The field's type must be `opaque`, directly or through typedefs, or an array
  or optional of it; then each element carries the type.
- `<Syscall>` and `<argument>` are the `name`s in `syscalls.yaml`; the
  argument must be a span of exactly one syscall of that name.
- `one` is a single encoding; `many` is several, back to back.

A listed field's shape is its own shape followed by `carrying(one,y)` or
`carrying(many,y)`, with `y` the digest shape of `<InnerType>`, resolved with
the enclosing declarations on the stack, so a carried type that refers back
to one of them is `recursive#k`. A listed span's `shape` gets the same suffix.
So changing the carried type changes every digest that reaches the field,
renaming it (in the `.x` files and this list together) changes nothing, and a
change from `one` to `many` changes the digest. An unknown owner, field,
syscall or argument, an inner type that does not name exactly one
declaration, a field that is not opaque, an argument that is not a span, a
duplicate entry, a malformed line and a missing file are exit 2.

The list is maintained by hand. An opaque field or span that carries XDR and
is not listed is not covered: changing the type it carries changes no digest.
Anyone adding an opaque field or span that carries XDR must list it. Opaque
bytes whose type depends on the contract or on a selector (calldata, return
buffers, auth token payloads, retrocausal queue entries) have no single type
and are not listed.

For a packed opaque field such as `TxEmittedEvent.serialized_event`, the
digest covers only the byte bound. The field holds `num_topics` consecutive
`Topic` values followed by application data. For the `public_key` and
`signature` spans of `VerifySignature` and for
`ChangePublicKeyRegistration.key_bytes`, a scheme argument selects the byte
layout. The digest covers the scheme's enum codes. A change to the selected
arm's layout alone leaves the digest unchanged.

### Bitsets

An integer typedef that holds a set of flags is only `unsigned int` on the
wire, so its shape cannot show which bit means which flag. Moving
`StorageDeltaFlags.ExclusiveLock` from bit 1 to bit 2 changes what both sides
mean by the same bytes. `digest-annotations.txt` declares each such typedef and
the enum whose values are its bits:

```text
bitset <Typedef> <FlagEnum>
```

`<Typedef>` must name exactly one typedef of a built-in integer (`int`,
`unsigned int`, `hyper`, `unsigned hyper`) and `<FlagEnum>` exactly one enum.
A listed typedef's shape is its own shape followed by `flags(enum(...))`, the
flag values as an enum shape, so moving, adding or removing a flag changes
every digest that reaches the typedef (procedures and `syscalls` alike), and
renaming one changes nothing. An unknown or wrong-kind name, a typedef of a
non-integer, a duplicate entry and a malformed line are exit 2.

The mapping is declared, never inferred from names. A bitset typedef that is
not listed is not covered; anyone adding one must list it. Listed today:
`hogd.InvokeFlagSet` (`hogd.InvokeFlag`) and `hogd.StorageDeltaFlagSet`
(`hogd.StorageDeltaFlags`). `hogd.BitMap` is a set of key IDs with no flag
enum and is not listed.

### Enum-valued integers

An integer field that holds a case of an enum is only an `int` on the wire,
so its shape cannot show which value means which code.
`SchedulerTransactionOutcome.error_code` is an `int` that holds an
`AuthErrorCode`, a `SchedulerErrorCode` or an `ExecResult`; renumbering
`SchedulerErrorCode`, or adding a code the gateway has never seen, changes
what the same bytes mean. `digest-annotations.txt` declares each such field and
the enums whose cases it holds:

```text
codes <Owner>.<field> <Enum> [<Enum> ...]
codes syscall:<Syscall>.<argument> <Enum> [<Enum> ...]
```

`<Owner>` must name exactly one struct or union (the field is then an arm or
the default), not a typedef. The field's type must be a built-in integer
(`int`, `unsigned int`, `hyper`, `unsigned hyper`), directly or through
typedefs, or an array or optional of one; then each element holds a code.
For a syscall, the names must identify one non-span integer input or output
in `syscalls.yaml`. Its shape in the syscalls digest gets the same suffix.
Each `<Enum>` must name exactly one enum. A listed field's shape is its own
shape followed by `codes(...)`, the shapes of its enums sorted as text and
joined by `,`, so the order the enums are listed in is free. Changing, adding
or removing a value of any listed enum changes every digest that reaches the
field, and renaming a case changes nothing. Which enum a value belongs to
(here `error_source` says) is not part of the shape. An unknown or wrong-kind
name, a field that is not an integer, an enum listed twice, a duplicate entry
and a malformed line are exit 2.

The mapping is declared, never inferred from names or comments. An
enum-valued integer field that is not listed is not covered; anyone adding
one must list it. A field typed as the enum needs no entry.
