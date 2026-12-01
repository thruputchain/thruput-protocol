// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// The outbound queue: the messages this chain sends to a consumer that
// verifies it as a light client. docs/outbound-queue.md is the specification;
// the comments here say what each type holds.
//
// This is not the event system. Events (event.x) are for the software that
// follows this chain, and a block commits to them only as a whole. The
// outbound queue is the one thing a block commits to with a short proof per
// entry, and it is priced and bounded as such.

/// Longest payload one outbound message may carry, in bytes.
/// `OutboundQueueInsert` rejects a longer one.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Most outbound messages one transaction may insert.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

/// Most hashes an [`OutboundMessageProof`] may carry: the depth of a queue of
/// 2^64 messages, the most `OutboundQueueState::length` can count.
const kMaxOutboundProofLen = 64;

/// The bytes a contract hands to `OutboundQueueInsert`. The chain does not
/// interpret them.
typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// An outbound message as the transaction that inserted it recorded it,
/// before the block closes and gives it a place in the queue.
struct TxOutboundMessage {
  /// The contract whose frame called `OutboundQueueInsert`.
  ContractAddress sender;
  OutboundMessagePayload payload;
};

/// One entry of the outbound queue, and the input of its leaf in the queue's
/// Merkle tree: the leaf hash is `sha256(0x00 || XDR(OutboundMessage))`.
///
/// The chain supplies `sequence` and `sender`, so a consumer may rely on both
/// whatever the payload says.
struct OutboundMessage {
  ExtensionPoint ext;

  /// The message's position in the queue, counting from 0 at genesis and
  /// never reused. Assigned when the block closes, so the transaction that
  /// inserts a message cannot read it.
  unsigned hyper sequence;

  /// The contract whose frame called `OutboundQueueInsert`.
  ContractAddress sender;

  OutboundMessagePayload payload;
};

/// The Merkle tree hash of the outbound queue: RFC 6962 section 2.1 with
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

/// The whole outbound queue as of the end of one block, as that block's
/// `ProposalHeader` carries it.
///
/// The queue only grows: a later block's state has every message of an
/// earlier one at the same sequence, so a proof against a later state serves
/// for any earlier message.
struct OutboundQueueState {
  /// Messages inserted since genesis, and so the sequence the next one will
  /// take.
  unsigned hyper length;

  /// The root over those `length` messages.
  OutboundQueueRoot root;
};

/// Shows that `message` is in the outbound queue of `queue_length` messages.
///
/// The verifier takes an [`OutboundQueueState`] with this `length` from a
/// header it already trusts; the proof carries no root of its own, and
/// neither field of that state may come from the prover. `path` is the
/// RFC 6962 audit path for leaf `message.sequence` in a tree of
/// `queue_length` leaves, leaf-most hash first: at most
/// `ceil(log2(queue_length))` hashes. docs/outbound-queue.md gives the check.
///
/// Does not appear in a block: whoever holds the queue's messages makes one
/// on request.
struct OutboundMessageProof {
  OutboundMessage message;
  unsigned hyper queue_length;
  SHA256Hash path<kMaxOutboundProofLen>;
};

} // namespace hogd
