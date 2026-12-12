// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// The 32 bytes a contract passes to OutboundQueueInsert to identify one
/// outbound message. The chain does not interpret them.
typedef opaque OutboundMessageId[32]; // #[rust(newtype)]

/// One insert into the outbound queue: the contract that made it and the id
/// it inserted.
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  OutboundMessageId message_id;
};

/// The block's commitment to its outbound messages.
///
/// Each sender's messages in the block form that sender's outbox, which is
/// hashed on its own: the ids of its inserts that commit, sorted, so their
/// order does not depend on the order in which transactions ran. An id
/// inserted k times appears k times.
///
/// Not specified here: how an outbox is hashed, and how the block commits to
/// its outboxes' hashes.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
