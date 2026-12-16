// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// The 32 bytes a contract passes to OutboundQueueInsert to identify one
/// outbound message. The chain does not interpret them.
typedef opaque OutboundMessageId[32]; // #[rust(newtype)]

/// One outbound message: a sender and the id it chose. Each is one leaf of the
/// block's tree of outbound messages (see [`OutboundHash`]).
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  /// The id that contract passed to OutboundQueueInsert.
  OutboundMessageId message_id;
};

/// A batch of outbound messages.
typedef OutboundMessage OutboundMessageBatch<>;

/// Root of the block's Merkle tree of outbound messages: the Merkle Tree Hash
/// of RFC 6962, section 2.1, with SHA-256.
///
/// A leaf is a message behind a domain separator, as for the other hashes
/// that use one (see preimage.x):
///
/// ```text
/// cxs(DomainSeparator("OutboundMessage")) || cxs(OutboundMessage)
/// ```
///
/// `DomainSeparator("OutboundMessage")` has an `ext` of 0 and the bytes of the
/// name as its `domain_separator`. The message is its 64 bytes: `sender`, then
/// `message_id`.
///
/// The tree over those leaves is the RFC's, unchanged, so a standard verifier
/// checks it. A leaf's hash is SHA-256(0x00 || leaf), and an inner node's is
/// SHA-256(0x01 || left || right): those two bytes are the RFC's own, and
/// tell a leaf from a node. A tree of n leaves splits after the largest power
/// of two smaller than n. With no leaves, the root is SHA-256 of the empty
/// string.
///
/// The leaves are the messages with an insert that commits, each once, in
/// ascending order of `sender`, then `message_id`. A sender that inserts the
/// same `message_id` more than once in a block has one leaf for it, so a
/// contract that needs every insert to be seen must make its ids unique. The
/// root does not depend on the order in which transactions ran.
///
/// A proof that a message is in the block is its leaf's audit path, as in
/// RFC 6962, section 2.1.1.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
