// clang-format off
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// Max payload bytes of one outbound message.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Max outbound messages one transaction may insert.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// One outbound message, stored in the block's merkle-patricia trie of
/// outbound messages. This is the plain trie, not the prefix trie the events
/// use:
///
/// - key: the leading `sender`, `tx_hash` and `sequence_number` of
///   XDR(OutboundMessage);
/// - value: the remainder, XDR of `payload`.
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  /// The transaction that inserted it.
  TransactionHash tx_hash;
  /// Its position among that transaction's inserts that commit, from 0.
  unsigned int sequence_number;
  OutboundMessagePayload payload;
};

/// Root of a block's trie of outbound messages.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
