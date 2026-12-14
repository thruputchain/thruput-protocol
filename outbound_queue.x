// clang-format off
%#include "transaction.hh"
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
/// The field order is the key's byte order. All of one sender's messages
/// share the first 32 bytes, and every insert of one `message_id` by that
/// sender shares the first 64. A consumer that asks only whether `sender`
/// sent `message_id` checks those 64 bytes and need not interpret the rest.
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  OutboundMessageId message_id;
  /// The transaction that made the insert.
  TransactionHash tx_hash;
  /// Tells apart the inserts of one `message_id` that one `sender` makes in
  /// one transaction. If k of them commit, they are numbered 0 to k-1, so the
  /// number does not depend on what else the transaction inserted.
  unsigned int occurrence;
};

/// Root of the block's merkle-patricia trie of outbound messages, the kind of
/// trie behind `TxsHash` and `EventsHash`. Every insert that commits is one
/// leaf:
///
/// - key: XDR([`OutboundMessage`]), 100 bytes;
/// - value: empty.
///
/// No two inserts share a key, because a [`TransactionHash`] commits once. A
/// sender that inserts the same `message_id` k times therefore has k leaves,
/// whose keys differ only after their first 64 bytes. The root does not depend
/// on the order in which transactions ran.
///
/// Not specified here: the trie's node and proof format.
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
