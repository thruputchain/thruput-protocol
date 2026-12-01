// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound queues: the messages this chain sends to consumers that verify it
// as a light client, one queue per destination. docs/outbound-queue.md is the
// specification; the comments here say what each type holds.
//
// This is not the event system. Events (event.x) are for the software that
// follows this chain. An outbound queue is for a party that does not, and is
// priced and bounded as such.

/// Longest payload one outbound message may carry, in bytes.
/// `OutboundQueueInsert` rejects a longer one.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Most outbound messages one transaction may insert, over all queues. A
/// block is bounded as well, by `kConfigParamMaxOutboundMessagesPerBlock`.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

/// Names one outbound queue: 256 bits, by convention the chain id of the
/// destination the queue's messages are for.
///
/// The chain does not interpret it. Two ids name the same queue exactly when
/// their 32 bytes are equal, and a queue exists from the first message
/// inserted under its id. An id that is a number is written big-endian, most
/// significant byte first.
typedef opaque OutboundQueueId[32]; // #[rust(newtype)]

/// The bytes a contract hands to `OutboundQueueInsert`. The chain does not
/// interpret them.
typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// One entry of an outbound queue, and the input of its leaf in the queue's
/// Merkle tree: the leaf hash is `sha256(0x00 || XDR(OutboundMessage))`.
///
/// The chain supplies `queue`, `sequence` and `sender`, so a consumer may
/// rely on all three whatever the payload says.
struct OutboundMessage {
  ExtensionPoint ext;

  /// The queue this is an entry of.
  OutboundQueueId queue;

  /// The message's position in that queue, counting from 0 at the queue's
  /// first message and never reused. Assigned when the block closes, so the
  /// transaction that inserts a message cannot read it.
  unsigned hyper sequence;

  /// The contract whose frame called `OutboundQueueInsert`.
  ContractAddress sender;

  OutboundMessagePayload payload;
};

/// The Merkle tree hash of one outbound queue: RFC 6962 section 2.1 with
/// SHA-256, over the queue's messages in sequence order, each as
/// XDR([`OutboundMessage`]).
///
/// ```text
/// root({})       = sha256("")
/// root({m})      = sha256(0x00 || XDR(m))
/// root(m[0..n))  = sha256(0x01 || root(m[0..k)) || root(m[k..n)))
/// ```
///
/// where `k` is the largest power of two less than `n`.
typedef SHA256Hash OutboundQueueRoot; // #[rust(newtype)]

/// One outbound queue as of the end of a block, and the input of its leaf in
/// the tree over all queues: the leaf hash is
/// `sha256(0x00 || XDR(OutboundQueueState))`.
///
/// A queue only grows: a later state has every message of an earlier one at
/// the same sequence.
struct OutboundQueueState {
  ExtensionPoint ext;

  OutboundQueueId id;

  /// Messages inserted into this queue since its first, and so the sequence
  /// the next one will take. Never 0: a queue with no message does not
  /// exist.
  unsigned hyper length;

  /// The root over those `length` messages.
  OutboundQueueRoot root;
};

/// The Merkle tree hash over every outbound queue: the same RFC 6962 tree as
/// [`OutboundQueueRoot`], over the queues in the order they were created,
/// each as XDR([`OutboundQueueState`]).
typedef SHA256Hash OutboundQueueSetRoot; // #[rust(newtype)]

/// Every outbound queue as of the end of one block, as that block's
/// `ProposalHeader` carries it.
///
/// A queue keeps its place in the order for good, so a later set has every
/// queue of an earlier one at the same index, in a state that extends the
/// earlier one.
struct OutboundQueueSet {
  /// The number of queues: ids that have had a message inserted.
  unsigned hyper count;

  /// The root over those `count` queues.
  OutboundQueueSetRoot root;
};

} // namespace hogd
