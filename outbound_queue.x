// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound queues: messages for consumers that verify this chain as a light
// client, one queue per destination. Not the event system (event.x).
//
// A block's messages join their queues when it closes, ordered by the
// inserting transaction's TransactionHash, then by insertion order. Queues
// created in the same block are ordered by id.

/// Max payload bytes of one outbound message.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Max outbound messages one transaction may insert, over all queues.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

/// Names a queue; by convention the destination's chain id, big-endian.
typedef opaque OutboundQueueId[32]; // #[rust(newtype)]

typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// One queue entry. Its leaf hash is sha256(0x00 || XDR(OutboundMessage)).
struct OutboundMessage {
  ExtensionPoint ext;
  OutboundQueueId queue;
  /// Position in the queue, from 0. Assigned when the block closes.
  unsigned hyper sequence;
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  OutboundMessagePayload payload;
};

/// RFC 6962 Merkle tree hash (SHA-256) over a queue's messages, in sequence
/// order.
typedef SHA256Hash OutboundQueueRoot; // #[rust(newtype)]

/// One queue as of the end of a block. Its leaf hash is
/// sha256(0x00 || XDR(OutboundQueueState)).
struct OutboundQueueState {
  ExtensionPoint ext;
  OutboundQueueId id;
  /// Messages inserted so far; never 0.
  unsigned hyper length;
  OutboundQueueRoot root;
};

/// RFC 6962 Merkle tree hash over every queue's state, in order of creation.
typedef SHA256Hash OutboundQueueSetRoot; // #[rust(newtype)]

/// Every outbound queue as of the end of a block.
struct OutboundQueueSet {
  /// Number of queues.
  unsigned hyper count;
  OutboundQueueSetRoot root;
};

} // namespace hogd
