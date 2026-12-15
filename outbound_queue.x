// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).

/// The 32 bytes a contract passes to OutboundQueueInsert to identify one
/// outbound message. The chain does not interpret them.
typedef opaque OutboundMessageId[32]; // #[rust(newtype)]

/// One insert into the outbound queue, and the key of its leaf in the block's
/// trie of outbound messages (see [`OutboundHash`]).
///
/// The field order is the key's byte order, so all of one sender's messages
/// share the first 32 bytes of their keys.
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  /// The id that contract passed to OutboundQueueInsert.
  OutboundMessageId message_id;
  /// Tells apart the inserts of one `message_id` by one `sender` in one
  /// block. If k of them commit, in any of the block's transactions, their
  /// leaves are numbered 0 to k-1. Which insert gets which number is not
  /// defined: the leaves do not otherwise differ.
  unsigned int occurrence;
};

/// Root of the block's Merkle-Patricia trie of outbound messages, the kind of
/// trie behind `TxsHash` and `EventsHash`. Every insert that commits is one
/// leaf:
///
/// - key: XDR([`OutboundMessage`]), 68 bytes;
/// - value: empty.
///
/// The trie depends only on how many times each sender inserted each
/// `message_id`, not on which transactions did so or in what order they ran.
///
/// The key with `occurrence` 0 is present exactly when the sender inserted the
/// `message_id` in this block. The sender inserted it k times when the key
/// with k-1 is present and the key with k is not.
///
/// Not specified here: the trie's node and proof format.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
