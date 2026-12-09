// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// The 32 bytes a contract passes to OutboundQueueInsert to identify one
/// outbound message. The chain does not interpret them.
typedef opaque OutboundMessageId[32]; // #[rust(newtype)]

/// One insert into the outbound queue, and one leaf of the block's tree of
/// outbound messages (see [`OutboundHash`]).
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  OutboundMessageId message_id;
};

/// Root of a block's Merkle tree of outbound messages. Its leaves are the
/// block's inserts that commit, sorted by `sender`, then `message_id`, so
/// their order does not depend on the order in which transactions ran. A
/// sender that inserts the same `message_id` k times has k adjacent, identical
/// leaves.
///
/// Not specified here: the tree's node and proof format.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
