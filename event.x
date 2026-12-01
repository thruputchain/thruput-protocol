// clang-format off
%#include "types.hh"
%#include "rpc_types.hh"
%#include "exec_result.hh"
%#include "sc_val.hh"
%#include "transaction.hh"
%#include "outbound_queue.hh"

namespace hogd {
// clang-format on

// The event format puts the first N * 32 bytes of the data
// as the topics.

/// Maximum length in bytes for a serialized event.
/// Events exceeding this length will be rejected by the LogEvent syscall.
const kMaxEventLength = 1024; // #[rust(const=u32)]

/// Maximum number of events a single transaction may emit.
/// This keeps a single TxEventLog well below the RPC transport message limit.
const kMaxEventsPerTransaction = 1000; // #[rust(const=u32)]

/// Maximum number of topics that can be attached to an event.
/// Topics enable efficient indexing and filtering of events.
const kMaxTopics = 3;

/// A 32-byte topic used for event indexing.
/// Topics are prepended to the serialized event data. The num_topics field
/// indicates how many of the leading 32-byte chunks are topics (up to kMaxTopics).
/// Downstream indexers use topics to efficiently filter events without deserializing.
typedef opaque Topic[32]; // #[rust(newtype)]

/// An event emitted by a contract during transaction execution.
/// Events are logged via the LogEvent syscall and stored in the transaction's event log.
///
/// The serialized_event field contains topic0 || topic1 || topic2 || data, where
/// the number of topic fields depends on num_topics.
/// This structure is the minimum unit forwarded to downstream indexing systems.
struct TxEmittedEvent {
  ContractAddress contract_address;
  unsigned int num_topics; // <= kMaxTopics
  opaque serialized_event<kMaxEventLength>;
};

/// What one transaction produced: its result, its root frame's output, the
/// gas it consumed, the events it emitted and the outbound messages it
/// inserted.
///
/// A block's `events_hash` ([`EventsHash`]) commits to one of these per
/// transaction. The element a transaction contributes to that hash is
///
/// ```text
/// XDR(TxEventLog) || XDR(NondeterministicProposalData)
/// ```
///
/// The appended proposal data binds the nondeterministic inputs used during
/// execution to the hash. Signature-wrapper bytes are deliberately not
/// included: TransactionHash identifies the inner Transaction independently
/// of its signatures, so validators with different valid wrappers compute the
/// same hash.
///
/// The hash commits to the block's elements as a set and gives no short
/// proof of any one of them: showing that a transaction, or one of its
/// events, is in a block takes every element of the block. The outbound
/// messages are the exception, because the block's `outbound_queue` commits
/// to them a second time, in a Merkle tree (outbound_queue.x).
///
/// `tx_hash` is the identity of the transaction the submitter signed, not of
/// the [`ProposedTransaction`] the proposer assembled from it, so a
/// submitter can compute it before submission and use it to find its own
/// events. See [`TransactionHash`].
///
/// `root_output` carries the InvocationFrameOutput of the transaction's
/// root frame: the Return buffer on success, the Abort buffer on a
/// deterministic revert, or the Fault variant when no root output was
/// produced (e.g., non-deterministic failure).  Downstream indexers and
/// the receipt-read paths surface this as `return_data`/`abort_data`.
///
/// `gas_consumed` is the gas the whole transaction consumed: the root frame,
/// every frame it invoked, and the pre-execution validation of attached
/// contracts. On an out-of-gas fault it is the transaction's gas limit. It
/// is part of the element, so the events hash commits to it and every
/// validator's re-execution must reproduce it.
///
/// `events` and `outbound_messages` are each in the order the transaction
/// produced them. Both hold only what committed: an event or message from a
/// frame that reverted or faulted, or from a frame invoked by one, is
/// dropped with that frame's storage writes, so both are empty unless
/// `exec_result` is `ExecResultOK`.
struct TxEventLog {
  TransactionHash tx_hash; // sha256(Transaction)
  ExecResult exec_result;
  InvocationFrameOutput root_output;
  GasAmount gas_consumed;
  TxEmittedEvent events<kMaxEventsPerTransaction>;
  TxOutboundMessage outbound_messages<kMaxOutboundMessagesPerTransaction>;
};

/// Complete identification of a unique event within the blockchain.
/// This structure is not constructed during the main transaction workflow; instead,
/// it may be produced by downstream systems (indexers, APIs) that cross-reference
/// events across transactions and blocks.
/// The combination of tx_hash and sequence_number uniquely identifies
/// any event. The sequence_number distinguishes multiple events emitted by
/// the same transaction.
struct IdentifiedEvent {
  TransactionHash tx_hash; // sha256(Transaction)
  BlockHeight block_height;
  unsigned int sequence_number; // uniquifies the event
  TxEmittedEvent emitted_event;
};

} // namespace hogd
