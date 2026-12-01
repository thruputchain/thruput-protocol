// clang-format off
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).
//
// A block's messages, sorted by XDR encoding, are the leaves of an RFC 6962
// Merkle tree (SHA-256). Its root is the block's `outbound_hash`.

/// Max payload bytes of one outbound message.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Max outbound messages one transaction may insert.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

/// Names a destination; by convention its chain id, big-endian.
typedef opaque OutboundQueueId[32]; // #[rust(newtype)]

typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// One outbound message. `tx_hash` and `index` make it unique, so a consumer
/// can deduplicate by its hash.
struct OutboundMessage {
  OutboundQueueId queue;
  /// The transaction that inserted it.
  TransactionHash tx_hash;
  /// Its position among that transaction's inserts, from 0.
  unsigned int index;
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  OutboundMessagePayload payload;
};

/// Merkle root of a block's outbound messages; sha256("") when it has none.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
