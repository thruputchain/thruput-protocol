// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// The 32 bytes a contract passes to OutboundQueueInsert to identify one
/// outbound message. The chain does not interpret them.
typedef opaque OutboundMessageId[32]; // #[rust(newtype)]

/// One outbound message: a sender and the id it chose. Its XDR is the key of
/// the message's leaf in the block's trie of outbound messages (see
/// [`OutboundHash`]).
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  /// The id that contract passed to OutboundQueueInsert.
  OutboundMessageId message_id;
};

/// A batch of outbound messages.
typedef OutboundMessage OutboundMessageBatch<>;

/// Root of the block's Merkle-Patricia trie of outbound messages, the kind of
/// trie behind `TxsHash` and `EventsHash`. Every message with an insert that
/// commits is one leaf:
///
/// - key: XDR([`OutboundMessage`]), 64 bytes: `sender`, then `message_id`;
/// - value: empty.
///
/// The trie is a set. A sender that inserts the same `message_id` more than
/// once in a block has one leaf for it, so a contract that needs every insert
/// to be seen must make its ids unique. The root does not depend on the order
/// in which transactions ran.
///
/// A consumer can compute a key itself: `sender` inserted `message_id` in this
/// block exactly when the key is present.
///
/// Not specified here: the trie's node and proof format.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
