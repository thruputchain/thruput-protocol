// clang-format off
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

// Outbound messages: for consumers that verify this chain as a light client.
// Not the event system (event.x).
//
// Every message since genesis is a leaf of one RFC 6962 Merkle tree
// (SHA-256). Each block appends its messages, sorted by XDR encoding.

/// Max payload bytes of one outbound message.
const kMaxOutboundMessageLen = 256; // #[rust(const=u32)]

/// Max outbound messages one transaction may insert.
const kMaxOutboundMessagesPerTransaction = 64; // #[rust(const=u32)]

typedef opaque OutboundMessagePayload<kMaxOutboundMessageLen>; // #[rust(newtype)]

/// One outbound message. Unique, so a consumer can deduplicate by its hash.
struct OutboundMessage {
  /// The contract that called OutboundQueueInsert.
  ContractAddress sender;
  /// The transaction that inserted it.
  TransactionHash tx_hash;
  /// Its position among that transaction's inserts, from 0.
  unsigned int sequence_number;
  OutboundMessagePayload payload;
};

/// Preimage of `ProposalHeader::outbound_hash`.
struct OutboundQueueCommit {
  /// Messages inserted since genesis.
  unsigned hyper count;
  /// Merkle root over them.
  SHA256Hash root;
};

/// sha256(XDR(OutboundQueueCommit)).
typedef SHA256Hash OutboundHash; // #[rust(newtype)]

} // namespace hogd
