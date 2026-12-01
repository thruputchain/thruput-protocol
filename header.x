// clang-format off
%#include "outbound_queue.hh"
%#include "parallel.hh"
%#include "transaction.hh"
%#include "types.hh"
%#include "validator.hh"

namespace hogd {
// clang-format on

/// Inputs fixed before executing a candidate block.
///
/// Supplied by the coordinator when it asks the scheduler to build a proposal;
/// the parent block is identified by the surrounding RPC. `proposer` and
/// `block_timepoint` are copied into the resulting [`ProposalHeader`].
struct ProposalContext {
  /// Network protocol version. `ProposalHeader` has no protocol field; the
  /// block's version is `ConsensusValue::protocol`.
  Protocol protocol;

  /// Block proposer. Nodes missing block data fetch it from the proposer.
  ValidatorID proposer;

  /// The block's timepoint, fixed by the coordinator before execution begins.
  TimePoint block_timepoint;
};

/// Header of a proposed block.
///
/// The consensus-facing summary of block execution: the fixed inputs of the
/// proposal together with the deterministic outputs of executing its
/// transactions. `ConsensusValue` embeds this header directly, so every field
/// is part of the block identity.
///
/// Travels on network.
struct ProposalHeader {
  ExtensionPoint ext;

  /// The hash of the network name, separating this network's blocks from
  /// those of other networks.
  NetworkHash network_hash;

  /// The hash of the post-block [`ConfigHashPreimage`]: the storage cost
  /// model, network configuration and default wallet.
  ConfigHash config_hash;

  /// Block proposer. Nodes missing block data fetch it from the proposer.
  ValidatorID proposer;

  /// The block's timepoint, fixed by the coordinator before execution begins.
  TimePoint block_timepoint;

  /// The height of this block.
  BlockHeight block_height;

  /// The Merkle root hash of the set of the block's [`TransactionHash`]es.
  /// Body hashes, not the [`SignedTransactionHash`]es `ProposalTxs` names
  /// the transactions by, so one body appears in the set once.
  TxsHash txs_hash;

  /// The hash of the storage contents after this block is applied.
  StorageShortHash storage_hash;

  /// The hash of what the block's transactions produced: results, root
  /// outputs, gas, events and outbound messages. A set hash, not a Merkle
  /// root; see [`EventsHash`].
  EventsHash events_hash;

  /// The outbound queue as of the end of this block: every message inserted
  /// in this block and in all the blocks before it. Equal to the parent
  /// block's when this block inserts none, and empty before the first
  /// message, when its `length` is 0 and its `root` is `sha256("")`.
  ///
  /// The block's messages join the queue in the order of the
  /// [`TransactionHash`] of the transaction that inserted them, compared as
  /// bytes, and within one transaction in the order of its
  /// `TxEventLog::outbound_messages`.
  OutboundQueueState outbound_queue;
};

} // namespace hogd
