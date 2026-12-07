# RPC conventions

This note is the rule for every RPC program in this repository. It covers
program numbers, versions, client negotiation, and the CI gate.

## 1. Registry

Every program number in the root `.x` files. The table records today's
allocations as they are, including the odd ones.

- Discovery v1 (`0x3eef0505`, `discovery_deprecated.x`, still served by chuckd)
  and Discovery v2 (`0x3eef0707`, `discovery.x`) use different numbers.
- Repair v1 and v2 share `0x2233cccc` across two files.
- Wallet and AuthMempool shared `0x8aa87aa7` until protocol #274 moved Wallet to
  `0x8aa87aa6`. The table shows the numbers as they are now.
- Numbers outside the local range are kept, not renumbered. Three programs use a
  decimal number.

| Number | Program | Versions | File | Served by | Gated | Retired |
|---|---|---|---|---|---|---|
| `0x20000000` | Operator | 1 | `operator.x` | Rust coordinator (planned; other daemons later) | yes | — |
| `0x11117667` | CoordScheduler | 1 | `coord_sched.x` | coordinator | no | — |
| `0x2233cccc` | Repair | 1, 2 | `repair_deprecated.x` (v1), `repair.x` (v2) | — | no | — |
| `0x3eef0505` | Discovery | 1 | `discovery_deprecated.x` | chuckd | no | — |
| `0x3eef0707` | Discovery | 2 | `discovery.x` | — | no | — |
| `0x4321aaaa` | IndexerBlockExplorer | 1 | `indexer.x` | indexer | intro only | — |
| `0x4321aaac` | EventIndexer | 1 | `indexer.x` | event server | no | — |
| `0x4321abcd` | Catchup | 1 | `catchup.x` | — | no | — |
| `0x44424757` | DbGateway | 1 | `db_gateway.x` | DB | intro only | — |
| `0x56475759` | ViewGateway | 1 | `view_gateway.x` | executor | intro only | — |
| `0x76671111` | SchedulerCoord | 1 | `sched_coord.x` | scheduler | no | — |
| `0x7ee79996` | SchedEvent | 1 | `sched_event.x` | — | no | — |
| `0x7ee79997` | SchedExec | 1 | `sched_exec.x` | — | no | — |
| `0x7ee79998` | SchedDb | 1 | `sched_db.x` | — | no | — |
| `0x7ee79999` | ExecutorSched | 1 | `exec_sched.x` | — | no | — |
| `0x7ee7aaaa` | SchedGateway | 1 | `sched_gateway.x` | scheduler | intro only | — |
| `0x88887ee7` | DbSched | 1 | `db_sched.x` | — | no | — |
| `0x8aa81224` | EventExecutor | 1 | `event_rpc.x` | — | no | — |
| `0x8aa81226` | EventSched | 1 | `event_rpc.x` | — | no | — |
| `0x8aa87aa6` | Wallet | 1 | `wallet.x` | chuckd (legacy) | no | — |
| `0x8aa87aa7` | AuthMempool | 1 | `auth_rpc.x` | — | no | — |
| `0x8aa87aa8` | AuthDB | 1 | `auth_rpc.x` | — | no | — |
| `0x8aa87aa9` | DBAuth | 1 | `auth_rpc.x` | — | no | — |
| `0x8aa87aaa` | MempoolAuth | 1 | `auth_rpc.x` | — | no | — |
| `0x8ee82002` | Dogwood | 1 | `dogwood.x` | — | no | — |
| `0x8ee88ee8` | DogwoodAPI | 1 | `dogwood_rpc.x` | — | no | — |
| `0x9aa92002` | SCP_Handle | 1 | `scp_handle.x` | — | no | — |
| `0x9aa93003` | SCP_Control | 1 | `scp_control.x` | — | no | — |
| `0xbbeebbee` | Debug | 1 | `debug.x` | — | no | — |
| `3123124` | blank_rpc | 1 | `test_rpc.x` | test only | no | — |
| `12341234` | LoadgenInterface | 1 | `loadgen.x` | — | no | — |
| `44444444` | DatabaseToExecutorInterface | 1 | `executor_to_db_rpc.x` | — | no | — |

"—" in "Served by" means the `.x` file does not say. Add the daemon when you
touch the row. The machine-readable gate list is `rpc-gate.txt`, not this
table. Keep them in step.

New programs take the next free number from `0x20000000` upward. This is the
RFC 5531 range for local administration. Later versions of a program keep its
number.

## 2. Version rule

These changes need a new program version:

- an incompatible change to an argument or reply type, including reordering
  fields;
- a new value in an enum the `.x` file marks closed;
- a change to what a procedure means.

Adding a procedure needs no new version.

A new version gets **new type names and new procedure names** (`Operator2Status`,
`operator2_status`). It keeps the procedure numbers. The old version's types
stay unchanged.

Where these rules come from, and what can change later:

- **Type names** come from XDR. RFC 4506 has one namespace for type and
  constant names, with no scope per program version, and we compile all `.x`
  files together. So a changed type needs a new name. This is the usual
  ONC-RPC practice (NFSv3 names its types `fattr3`, `GETATTR3res`). We expect
  to keep this rule.
- **Procedure names** come from our tools, not from the RPC language. RFC 5531
  §12.2 only requires a procedure name to be unique inside its version. x23c
  and xdrc already scope procedures by version (in Rust,
  `Operator_Operator1::operator_status`). goxdr does not: it emits one Go type
  per procedure name (`xdrProc_operator_status`), so two versions with the same
  procedure name do not compile. When goxdr scopes procedures by version, or
  the Go bindings stop building these programs, a new version can keep its
  procedure names. The procedure numbers stay the same either way.

## 3. Adjacent versions

During a rollout, a daemon serves the old and new versions on the same socket.
The `.x` file keeps both version blocks.

- Remove the older block after one release cycle in which no supported release
  calls it.
- Removing it means listing the version as retired, in the registry and in
  `rpc-gate.txt` (`retired <program-number> <version>`), in the same PR.

## 4. Clients negotiate

- A client calls the highest version it knows.
- On `PROG_MISMATCH{low, high}`, it retries with the highest version it knows
  that it has **not tried** and that lies in `[low, high]`. If there is none, it
  stops: the client and server share no version.
- `PROG_UNAVAIL`: this endpoint does not serve the program.
- `PROC_UNAVAIL`: this server does not offer that procedure.

## 5. Names that new releases can extend

Where a set of names will grow (like position names), use a bounded string that
the `.x` comments document. Do not use an enum. Enums are for sets that are
closed by design: an old client cannot decode a new enum value. Readers must
accept a string name they do not know, because it decodes.

## 6. Gate

A program becomes gated when it adopts these conventions. `rpc-gate.txt` is the
machine-readable gate list. To gate a program, add `gate <file.x>` to
`rpc-gate.txt` in the PR that adopts the conventions.

CI then fails on any xdrcompat finding that involves a gated file. In a gated
file every enum is closed, so adding a case to an existing enum is also a
finding. The gate checks layout. Reviewers check meaning: what a field or procedure means, and
field order.

How the tool applies the gate:

- xdrcompat reads `rpc-gate.txt` at both the base and the head revision. The
  gated files are the union of both, so a PR cannot ungate a file. Ungating
  takes a separate change.
- `gate-proc <program-number> <version> <procedure-number>` gates findings
  affecting that procedure. Every enum its arguments or result reach is closed,
  including enums declared in other files. The program number accepts hex or decimal. Both
  revisions contribute gates. The four shape intro procedures use this rule
  so sibling procedures can continue to evolve independently.
- `retired <program-number> <version>` lines come from the head revision only.
  The program number is hex (`0x20000000`) or decimal, not a name, because two
  programs can share a short name. A retirement lands in the same PR that
  removes the version block.
- Exit codes: 0 clean, 1 advisory findings only, 3 a gated finding, 2 error.
  CI fails on 2 and 3.

See [`scripts/xdrcompat/README.md`](../scripts/xdrcompat/README.md) for the
exact rules.

## /health schema

[`schemas/health-v1.json`](../schemas/health-v1.json) is the JSON Schema for the
HTTP `/health` response. It keeps the fields hogd already returns and adds
`schema`, `role`, `build`, `protocol_token`, `readiness`, `readiness_detail`,
and `positions`.

- `status` and `current_block_height` stay for existing hogd consumers.
  `status` maps from readiness: `starting`, `ok`, or `error`.
  `current_block_height` is the main position of the daemon, and `-1` while that
  position is absent.
- Readiness is lowercase (`starting`, `ready`, `not_ready`). Hashes are
  lowercase hex. A missing hash is left out. Times are RFC 3339 UTC.
- Consumers ignore fields they do not know. A breaking change makes a
  `thruput-health-v2` schema.
- `/health` returns 200 whenever the process answers. `/livez` returns 200 while
  the process runs. `/readyz` returns 200 only when readiness is `ready`, and
  503 otherwise.

### Readiness

- The coordinator is `starting` until it is registered with its scheduler and
  genesis is done (it has a committed tip). Then `ready`. Other daemons define
  their own start condition.
- The coordinator does not report `not_ready` in Operator version 1. Serious
  failures are fail-stop, so there is no degraded state. The value stays in the
  enum because a new value later would need a new program version.
- Lag is not a readiness condition. Clients judge staleness by sampling.
- `/readyz` gates Kubernetes rollouts. That holds only when the old coordinator
  stops before the new one starts: the scheduler keeps the first registration,
  so an overlapping replacement is not supported.
- `/livez` is trivial. Do not add a liveness probe that restarts on a stall,
  because a restart hides the stall.

## Shape intro and program digests

`shape_intro.x` holds the shared shape-intro types (`ProcedureShapeList`,
`ShapeIntroResult`) used by the `*_intro_shapes` procedure in SchedGateway,
DbGateway, ViewGateway and IndexerBlockExplorer (procedures 6, 4, 3 and 7).

How the two sides use it:

- The client sends, per program, the number and digest of every procedure it
  will call on that program, the intro procedures included, taking the digests
  from the `program-digests.json` of the protocol commit it was built from.
- The server compares them with the digests of the protocol commit it was
  built from. It answers `SHAPE_INTRO_ACCEPTED`, or `SHAPE_INTRO_MISMATCHED`
  with one entry per differing procedure. The entry carries the server's
  digest, or none when the server does not serve that procedure.
- On `SHAPE_INTRO_ACCEPTED` the client skips the `ProtocolCommit` hash intro.
  On `PROC_UNAVAIL` the server predates this procedure: the client runs the hash
  intro as before. On a mismatch the client refuses the connection and reports
  the procedures and both digests.
- A protocol-override setting on the client (such as the gateway's
  `--hogd-protocol`) applies only to that hash-intro fallback.

`program-digests.json` records the shape digest of every procedure plus the
`syscalls`, `contractSpec` and `transactionHash` digests. CI checks that it is
current. After changing a `.x` file, `syscalls.yaml` or
`digest-annotations.txt`, regenerate it from `scripts/xdrcompat` with
`go run . digests --repo ../.. --out ../../program-digests.json`. See that
directory's README for what each digest covers.

A shape cannot show what opaque bytes hold or what an integer means. When you
add an opaque field or syscall span that carries XDR of a declared type, a
bitset typedef, or an integer field that holds a case of an enum, list it in
`digest-annotations.txt`, or changing what it carries will change no digest.
For packed opaque bytes such as `TxEmittedEvent.serialized_event`, the shape
covers only the byte bound, even though the field holds `num_topics` `Topic`
values followed by application data. A scheme argument selects the layout of
the public key and signature spans of `VerifySignature` and of
`ChangePublicKeyRegistration.key_bytes`. The shape includes the scheme's enum
codes. Changes within the selected arm's layout are invisible to it.
