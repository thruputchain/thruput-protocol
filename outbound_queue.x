// clang-format off
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).
//
// Each sending contract has its own queue: an RFC 6962 Merkle tree (SHA-256)
// over every message it has inserted. A block appends a contract's messages
// to its queue, sorted by XDR encoding.

/// Max payload bytes of one outbound message.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Max outbound messages one transaction may insert.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// One outbound message. Unique, so a consumer can deduplicate by its hash.
struct OutboundMessage {
  /// The transaction that inserted it.
  TransactionHash tx_hash;
  /// Its position among that transaction's inserts, from 0.
  unsigned int sequence_number;
  OutboundMessagePayload payload;
};

/// A contract's outbound queue: the item at its `OutboundQueue` storage key.
/// Holds what appending needs, not the messages.
struct OutboundQueueData {
  /// Messages inserted so far.
  unsigned hyper count;
  /// Roots of the complete subtrees those messages split into, largest first:
  /// one per set bit of `count`.
  SHA256Hash peaks<64>;
};

/// Root of the merkle-patricia trie over every outbound queue:
///
/// - key: the queue's ContractAddress;
/// - value: the queue's Merkle root.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
