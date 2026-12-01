// clang-format off
%#include "auth_token.hh"
%#include "contract.hh"
%#include "storage_cost.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

/// Names one consensus-critical configuration parameter.
///
/// Append-only: an id, once assigned, means that parameter forever, and a
/// retired parameter keeps its id rather than freeing it for reuse.
enum ConfigParamID {
  kConfigParamMaxSHA256Buffers = 0,
  kConfigParamMaxCrossInvokeDepth = 1,
  kConfigParamMaxNewContractsPerTx = 2,
  kConfigParamMaxBytestringLen = 3,
  kConfigParamMaxContractSizeBytes = 4,
  kConfigParamMaxSavepointDepth = 5,
  kConfigParamMaxSHA256BufferBytes = 6,
  kConfigParamMaxAuthTokenDepth = 7,
  kConfigParamMaxRv32CodeBytes = 8,
  kConfigParamMaxRv32MemoryBytes = 9,
  kConfigParamMaxAuthTokens = 10,
  kConfigParamMaxCalldataLen = 11,
  kConfigParamMaxReturnBufferLen = 12,
  kConfigParamMaxTxGas = 13,
  kConfigParamMinRv32ArtifactVersion = 14,
  kConfigParamMaxRv32ArtifactVersion = 15,
  kConfigParamMaxSubtransactionOutputBytes = 16,
  kConfigParamMinSyscallApiMinor = 17,
  kConfigParamMaxSyscallApiMinor = 18,
  kConfigParamMaxOutboundMessagesPerBlock = 19
};

/// One configuration parameter and the value in force for it.
///
/// Serves both uses of that pairing: `NetworkConfigV0` states a chain's
/// configuration as a list of these, and is meant to carry one per parameter
/// being changed by a consensus upgrade, where everything a block does not
/// name keeps the value it already has. No upgrade mechanism exists yet:
/// `ConsensusValue::upgrades` is opaque, and the node leaves it empty. Each arm
/// carries its own type, so a future parameter need not be an `unsigned int`.
///
/// There is no `default` arm on purpose: a node that cannot name a parameter
/// cannot know what value is in force for it, so an unrecognized id must fail
/// to decode rather than decode to something the node then ignores.
union ConfigParam switch (ConfigParamID param)
{
case kConfigParamMaxSHA256Buffers:
  /// Concurrently open incremental SHA-256 buffers permitted per invocation
  /// frame (`SHA256Update`, `SHA256Copy`, `SHA256Finalize`). 32 is the value
  /// in force for a configuration that does not state one.
  unsigned int max_sha256_buffers;

case kConfigParamMaxCrossInvokeDepth:
  /// Invocation frames one transaction may have open at once, counting every
  /// invoke rather than only the savepoint-pushing ones that
  /// `kConfigParamMaxSavepointDepth` bounds. Each open frame holds a live contract
  /// runtime, so this is what stops a recursive call chain from growing until
  /// the executor runs out of room for it. 16 is the value in force for a
  /// configuration that does not state one.
  unsigned int max_cross_invoke_depth;

case kConfigParamMaxNewContractsPerTx:
  /// Contracts one transaction may attach in `contracts_to_deploy`.
  ///
  /// Counted over what is attached rather than what a contract goes on to
  /// deploy: the executor holds every attached contract for the whole
  /// transaction, and the ones deployed are a subset chosen during execution.
  /// Attaching the same contract twice is rejected outright, so the count is
  /// over distinct contracts either way. 4 is the value in force for a
  /// configuration that does not state one.
  ///
  /// Together with `kConfigParamMaxContractSizeBytes` this is what bounds the
  /// transaction's final commit batch, which the executor sends to storage as
  /// a single message. A chain must set the pair low enough that the largest
  /// batch it admits still fits that message; the node rejects a genesis
  /// that does not.
  unsigned int max_new_contracts_per_tx;

case kConfigParamMaxBytestringLen:
  /// Bytes one bytestring storage item may hold, checked where a contract
  /// writes one rather than where one is read, so that lowering it leaves
  /// existing items readable instead of stranding state.
  ///
  /// `kBytestringCeilingLen` bounds this. A chain must also keep it low
  /// enough that its own storage engine handles the largest item it thereby
  /// admits; the ceiling does not guarantee that.
  unsigned int max_bytestring_len;

case kConfigParamMaxContractSizeBytes:
  /// Bytes one attached contract's code blob (`ContractBlob.data`) may hold,
  /// checked before any attached contract is verified or executed. It is
  /// the same quantity `contract_deployment_cost_per_byte` charges for.
  ///
  /// `kDefaultMaxContractSizeBytes` is the value in force for a
  /// configuration that does not state one. The wire format does not bound
  /// `ContractBlob`, so nothing here caps what a chain may state: a chain
  /// must keep it low enough that its own storage engine stores the largest
  /// contract it thereby admits, that every attached contract still fits a
  /// transaction (`kMaxBytesSignedTransaction`), and that the commit batch
  /// `kConfigParamMaxNewContractsPerTx` bounds fits one storage message.
  /// The node rejects a genesis that does not.
  unsigned int max_contract_size_bytes;

case kConfigParamMaxSavepointDepth:
  /// Storage savepoints one transaction may hold at once: one per successful
  /// `TryInvoke` whose writes are still held (finished siblings included),
  /// plus the one the root commit takes. A `TryInvoke` whose child would go
  /// past the limit still runs, then fails deterministically, as one that
  /// loses a lock conflict does, and its writes are discarded.
  /// 1024 is the value in force for a configuration that does not state
  /// one.
  ///
  /// Every open savepoint is a live nested VM on one executor thread, so a
  /// chain must keep this within what its executors' stacks hold; the
  /// node rejects a genesis above its build ceiling.
  unsigned int max_savepoint_depth;

case kConfigParamMaxSHA256BufferBytes:
  /// Legacy cumulative SHA-256 byte limit. Retained for wire compatibility
  /// and configuration hashing; no longer enforced. SHA256Update checks gas
  /// before processing input and keeps constant-size incremental state.
  unsigned int max_sha256_buffer_bytes;

case kConfigParamMaxAuthTokenDepth:
  /// Levels of `AuthTokenNode` nesting an auth token may carry, counted from
  /// its root, checked where a token is minted or forwarded into a view.
  /// `kAuthTokenMaxDepth` is the value in force for a configuration that
  /// does not state one. The wire type bounds a node's payload and its
  /// direct children (`kAuthTokenMaxLen`, `kAuthTokenMaxChildNodes`) but not
  /// the depth, so this is what bounds a token's total size.
  unsigned int max_auth_token_depth;

case kConfigParamMaxRv32CodeBytes:
  /// Bytes of code (`code_size` in the artifact header) an RV32 artifact may
  /// carry to be admitted as an attached contract.
  /// 262144 is the value in force for a configuration that does not state
  /// one.
  ///
  /// Checked where a contract is attached, not where a deployed one is
  /// instantiated, so lowering it leaves deployed contracts runnable. The
  /// artifact format itself does not bound the field; the node rejects a
  /// genesis above what its VM can translate.
  unsigned int max_rv32_code_bytes;

case kConfigParamMaxRv32MemoryBytes:
  /// Bytes of guest data memory (`memory_bytes` in the artifact header) an
  /// RV32 artifact may declare to be admitted as an attached contract.
  /// 65536 is the value in force for a configuration that does not state
  /// one.
  ///
  /// Checked at attachment like `kConfigParamMaxRv32CodeBytes`. Every
  /// invocation provisions and seeds the declared memory outside gas, so a
  /// chain raising this accepts that per-call cost; the node rejects a
  /// genesis above what its VM provisions.
  unsigned int max_rv32_memory_bytes;

case kConfigParamMaxAuthTokens:
  /// Auth token ids one call may carry in a list: `Invoke`'s
  /// `owned_auth_token_ids_list` and `Return`'s `returned_auth_token_ids`,
  /// each read as a `[u32]` span.
  ///
  /// Checked against the span's length before the ids are read, so a list
  /// past the bound is refused without being copied and what a rejected call
  /// costs does not scale with the memory that held it. The ids in a list are
  /// distinct and owned by the frame naming them, so this bounds what one
  /// frame hands another in a single call rather than what a frame may hold.
  ///
  /// Neither wire type bounds its list, and no value was in force before this
  /// parameter: a list was limited only by the memory holding it. A
  /// configuration omitting this one is not continuing an older rule: the
  /// value in force is 64.
  unsigned int max_auth_tokens;

case kConfigParamMaxCalldataLen:
  /// Bytes of calldata one invocation may be given, whether a transaction
  /// supplies it in `Invocation::calldata` or a contract supplies it in
  /// `Invoke`'s `calldata` span.
  ///
  /// Checked before the bytes are copied, so an oversized call is refused
  /// rather than materialized. `Calldata` is `opaque<>`, so the wire type
  /// bounds neither form and this is what bounds them in execution.
  /// `kConfigParamMaxReturnBufferLen` bounds the other direction the same
  /// way.
  ///
  /// The executor holds a frame's calldata for the life of that frame and
  /// every open frame holds its own, so a chain must keep this within what
  /// `kConfigParamMaxCrossInvokeDepth` frames of it leave room for. No value
  /// was in force before this parameter; for a configuration that does not
  /// state one, the value in force is 65536.
  unsigned int max_calldata_len;

case kConfigParamMaxReturnBufferLen:
  /// Bytes one invocation frame may return, whether to a calling frame or,
  /// from the root frame, into `TxEventLog::root_output`.
  ///
  /// Checked where the Return syscall writes a buffer, which is the only
  /// place one is built. A root frame's buffer is committed to by the events
  /// root, so what a chain states here it stores and serves for every
  /// transaction; together with the event bounds it is what keeps a
  /// `TxEventLog` inside the RPC transport message limit.
  ///
  /// `ReturnBuffer` bounded itself at 1024 bytes before this parameter, so a
  /// configuration omitting this one is continuing an older rule rather than
  /// lifting it: the value in force for a configuration that does not state
  /// one is 1024.
  unsigned int max_return_buffer_len;

case kConfigParamMaxTxGas:
  /// Gas one transaction may budget: the most a root `Invocation::gas_limit`
  /// may state.
  ///
  /// Checked before any attached contract is verified or any body runs, so
  /// a transaction over the bound is refused outright rather than clamped:
  /// the budget a transaction signs is the one it executes under or none.
  /// Subinvocations are already capped at their caller's remaining gas, so
  /// bounding the root bounds every frame.
  ///
  /// Native-token availability bounded a transaction's budget before this
  /// parameter, and nothing else did. A configuration omitting this one does
  /// not continue that rule: the value in force is `1,000,000,000`. A
  /// `GasAmount` rather than an `unsigned int` so that a chain may state any
  /// budget a transaction can.
  GasAmount max_tx_gas;

case kConfigParamMinRv32ArtifactVersion:
  /// Lowest RV32 artifact format version (`format_version` in the artifact
  /// header) admitted as an attached contract. 5 is the value in force for a
  /// configuration that does not state one, which is the oldest format
  /// admitted before this parameter.
  ///
  /// Checked where a contract is attached, like
  /// `kConfigParamMaxRv32CodeBytes`, not where a deployed one is
  /// instantiated: raising it stops new deployments in an old format and
  /// leaves contracts already deployed in one runnable. Retiring a format
  /// from execution is a separate decision about stored contracts.
  ///
  /// A node admits only formats it can read, so the node rejects a genesis
  /// whose range reaches below the oldest format its build reads, or whose
  /// minimum exceeds `kConfigParamMaxRv32ArtifactVersion`.
  unsigned int min_rv32_artifact_version;

case kConfigParamMaxRv32ArtifactVersion:
  /// Highest RV32 artifact format version admitted as an attached contract,
  /// checked with `kConfigParamMinRv32ArtifactVersion` and inclusive like it.
  /// The value in force for a configuration that does not state one is the
  /// newest format the node's build reads.
  ///
  /// This is what activates a format: a node whose build reads a newer
  /// format still refuses it until the chain's configuration admits it, so
  /// nodes on different builds agree on which contracts attach. The node
  /// rejects a genesis above the newest format its build reads.
  unsigned int max_rv32_artifact_version;

case kConfigParamMaxSubtransactionOutputBytes:
  /// Storage output one subtransaction may carry to storage, summed over its
  /// [`FlaggedStorageDelta`]s. A transaction writes one subtransaction at its
  /// root commit, holding everything the transaction writes (including the
  /// replay-cache and deployment records the executor adds), and in a
  /// proposal one more for each successful `TryInvoke` frame's lock probe,
  /// holding that frame's writes.
  ///
  /// Storage output counts the values a delta carries, not any encoding of
  /// it, so a node computes the same figure however its storage link frames
  /// deltas. Each delta has a fixed charge, which covers its storage key, its
  /// flags and every fixed-size value its arm carries. On top of that:
  ///
  ///   - `kDeltaTypeBytestringSet` adds the bytestring's length in bytes.
  ///   - `kDeltaTypeRetrocausalQueue` adds, for each entry in
  ///     `insert.added_entries` and in `consume.current_block_consumed`, a
  ///     fixed charge plus the entry's length in bytes.
  ///     `observed_concurrent_entries` are not counted, and neither is a delta
  ///     a validator adds only to carry them, for a queue the transaction did
  ///     not otherwise modify: a validator rebuilds both from the proposal's
  ///     recorded observations, which a proposer's batch does not carry, so
  ///     counting them would give the two different figures for the same
  ///     transaction. `kMaxConcurrentRcqReadsPerTx` bounds them instead.
  ///   - `kDeltaTypeAuthDataChange` adds a fixed charge for each entry in
  ///     `auth_data_change_signers`.
  ///
  /// The node defines the fixed charges and the value in force for a
  /// configuration that does not state this parameter.
  ///
  /// A root commit over the limit fails the transaction deterministically,
  /// as a fault in the root frame does: it is included, its body's effects
  /// are discarded, and its replay-cache record still commits. A `TryInvoke`
  /// lock probe over the limit fails that frame as a lock conflict does.
  ///
  /// A chain must keep the limit low enough that its nodes can send the
  /// largest subtransaction it admits, together with a validator's rebuilt
  /// observations, to storage in one message; hogd rejects a genesis that
  /// does not.
  unsigned int max_subtransaction_output_bytes;

case kConfigParamMinSyscallApiMinor:
  /// Lowest syscall API minor version an RV32 artifact may declare and be
  /// admitted as an attached contract. `syscalls.yaml` defines the syscall
  /// API version and its compatibility rules; an artifact in format 7 or
  /// later declares the version its guest was built against. 0 is the value
  /// in force for a configuration that does not state one, which admits every
  /// minor up to the maximum.
  ///
  /// Only the minor is configurable. The major is fixed by what a node
  /// implements: an artifact declaring another major does not attach under
  /// any configuration.
  ///
  /// A guest built against an older minor calls a subset of what a newer one
  /// provides, so nothing in the API requires a floor. A chain raises this to
  /// stop admitting contracts built against a syscall API it considers too
  /// old.
  ///
  /// Checked where a contract is attached, like
  /// `kConfigParamMinRv32ArtifactVersion`, not where a deployed one is
  /// instantiated: raising it leaves contracts already deployed runnable. It
  /// does not apply to an artifact in format 5 or 6, which declares no minor;
  /// `kConfigParamMinRv32ArtifactVersion` is what stops those attaching.
  ///
  /// The node rejects a genesis whose minimum exceeds
  /// `kConfigParamMaxSyscallApiMinor`.
  unsigned int min_syscall_api_minor;

case kConfigParamMaxSyscallApiMinor:
  /// Highest syscall API minor version an RV32 artifact may declare and be
  /// admitted as an attached contract, checked with
  /// `kConfigParamMinSyscallApiMinor` and inclusive like it. The value in
  /// force for a configuration that does not state one is the newest minor
  /// the node's build implements.
  ///
  /// This is what activates the syscalls a minor adds: a guest built against
  /// minor n may call anything introduced up to n, and a node whose build
  /// implements a newer minor still refuses an artifact declaring it until
  /// the chain's configuration admits it, so nodes on different builds agree
  /// on which contracts attach. A chain that relies on that MUST state this
  /// parameter. The node rejects a genesis above the newest minor its build
  /// implements.
  unsigned int max_syscall_api_minor;

case kConfigParamMaxOutboundMessagesPerBlock:
  /// Outbound messages the transactions of one block may insert, over all
  /// outbound queues (outbound_queue.x). 1024 is the value in force for a
  /// configuration that does not state one.
  ///
  /// A block's messages take their places when the block closes, in an order
  /// that does not exist until then, and are hashed into their queues' Merkle
  /// trees one after another. That work cannot be spread over the block's
  /// execution as the rest of it is, so this is what bounds it.
  ///
  /// It limits the block, not a transaction, so execution alone cannot
  /// enforce it: which of two concurrent transactions is the one past the
  /// limit depends on the order they commit. A proposer leaves a transaction
  /// whose inserts would take the block past the limit out of the block, as
  /// it leaves out one that loses a lock conflict. The transaction is not
  /// failed and may be included in a later block. A proposed block whose
  /// transactions insert more than the limit is invalid.
  ///
  /// No transaction can insert more than a block may hold, so
  /// `OutboundQueueInsert` fails once a transaction has inserted this many,
  /// as it does at `kMaxOutboundMessagesPerTransaction`. A chain that states
  /// 0 offers no outbound queues: every insert fails.
  unsigned int max_outbound_messages_per_block;
};

/// The parameters a chain states, as a list rather than fixed fields. A new
/// parameter is then an id and a [`ConfigParam`] arm, with no new version here
/// and no change to the layout of anything embedding one.
///
/// `params` MUST be a prefix of the id space: ids run 0, 1, 2, ... in order,
/// with no gaps. The encoding is hashed into `ProposalHeader::config_hash`, so
/// permitting one arrangement per configuration is what gives it one hash. A
/// list that is unordered, repeats an id, or skips one must fail validation
/// rather than resolve to one of the values. The rule also bounds the list: a
/// prefix cannot be longer than the number of parameters that exist.
///
/// Ascending order alone would leave interior gaps legal, and a gap is what
/// makes the encoding ambiguous: a parameter at its default value could be
/// written down or left out. A prefix settles which -- below the list's length
/// a parameter is stated, past it it is not -- and makes resolving one an
/// index rather than a search.
///
/// A parameter absent from the list takes the value the protocol defines for
/// it. Absence says nothing about why: the list may be short because the
/// configuration predates the parameter, or because its creator declined to
/// state one it knew, and nothing on the wire tells those apart. A creator
/// SHOULD state every parameter it knows; a verifier cannot check that.
struct NetworkConfigV0 {
  ConfigParam params<>;
};

/// The consensus-critical execution parameters a block executes under.
///
/// A chain states its configuration at genesis. A parameter the
/// configuration does not state takes the value its [`ConfigParam`] arm
/// documents (see [`NetworkConfigV0`]).
///
/// One version, because `v0` states its parameters as a list: a new parameter
/// is an id and a [`ConfigParam`] arm, not a new arm here. The discriminant is
/// kept so that if a change ever does need one, it is a new case rather than a
/// silent reinterpretation of these bytes. A node meeting a version it cannot
/// name must fail to decode rather than guess what is in force.
union NetworkConfig switch (int v)
{
case 0:
  NetworkConfigV0 v0;
};

/// The network configuration committed to by ProposalHeader::config_hash.
/// New consensus-critical configuration belongs in this preimage.
struct ConfigHashPreimage {
  StorageCostModelXdr storage_cost_model;
  NetworkConfig network_config;

  /// The contract a root invocation of an undeployed address resolves to, as
  /// `GenesisConfiguration` states it and every `DbTip` carries it forward.
  ///
  /// It selects executing code, so a node running under a different one from
  /// its peers executes a different chain. Nothing else commits to it: a
  /// node's copy travels in the tip, which implementations are free to keep
  /// outside the state the storage hash covers, and some do. Committing to
  /// it here is what binds the value a node executes under to the one
  /// consensus agreed, rather than to whatever its own storage returns.
  DeployedContractHash default_wallet;
};

} // namespace hogd
