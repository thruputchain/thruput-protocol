// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// Max bytes of one outbound message.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// The bytes of one outbound message, as passed to OutboundQueueInsert.
typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// The hash of one outbound message:
///
/// ```text
/// sha256(cxs(DomainSeparator("OutboundMessage")) || cxs(OutboundMessagePayload))
/// ```
///
/// The block commits only to this hash. Its preimage, the message, is in the
/// transaction's events (see OutboundQueueInsert in syscalls.yaml).
typedef SHA256Hash OutboundMessageHash; // #[rust(newtype)]

/// One insert into the outbound queue, and one leaf of the block's tree of
/// outbound messages (see [`OutboundHash`]). A sender that inserts the same
/// message k times in a block has k identical leaves.
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  OutboundMessageHash message_hash;
};

/// Root of a block's tree of outbound messages: the Merkle Tree Hash of
/// RFC 6962, section 2.1, over the block's [`OutboundMessage`]s.
///
/// - The leaves are the block's inserts that commit, as XDR(OutboundMessage),
///   sorted by those bytes: by `sender`, then `message_hash`. Identical
///   inserts are adjacent leaves. The order does not depend on the order in
///   which transactions ran.
/// - A leaf's hash is `sha256(0x00 || XDR(OutboundMessage))`.
/// - An internal node's hash is `sha256(0x01 || left || right)`. A tree of
///   n > 1 leaves splits after the first k leaves, k the largest power of two
///   less than n. No node is ever duplicated to fill a level.
/// - The root of a block with no outbound messages is `sha256("")`.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
