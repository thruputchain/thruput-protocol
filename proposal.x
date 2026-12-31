// clang-format off
%#include "validator.hh"
%#include "transaction.hh"
%#include "types.hh"
%#include "header.hh"

namespace hogd {
// clang-format on

/// The most transactions a block may hold.
const kMaxBlockTransactions = 1000000; // #[rust(const=u32)]

/// The most bytes of nondeterministic data a block may hold. A `ProposalTxs`
/// at both limits fits in `kDogwoodMaxPayloadBytes`.
const kMaxNondeterministicDataBytes = 900000000; // #[rust(const=u32)]

/// The nondeterministic data of a proposal's transactions, by position.
// #[rust(no_clone)]
struct ProposalNondeterministicData {
  /// Where each transaction's bytes in `data` end; they start at the end
  /// before. Ends never decrease, and the last is the length of `data`.
  unsigned int ends<kMaxBlockTransactions>;
  /// Each transaction's XDR-encoded `NondeterministicProposalData`, back to
  /// back, for validators to replay. A default value must take no bytes.
  opaque data<kMaxNondeterministicDataBytes>;
};

/// Transaction-side payload for a proposal.
///
/// This is the payload a `ConsensusValue` commits to through
/// `ProposalTxsHash`. The signed transactions travel separately, since nodes
/// usually already hold them from transaction dissemination. Because the
/// payload names each transaction by its [`SignedTransactionHash`], a node
/// that holds a different signing of a body treats that transaction as
/// missing and fetches the proposer's encoding.
///
/// Travels on network.
// #[rust(no_clone)]
struct ProposalTxs {
  ExtensionPoint ext;

  /// Each hash identifies an exact signed transaction encoding. The
  /// positions of the hashes impose no execution order.
  SignedTransactionHash signed_hashes<kMaxBlockTransactions>;

  /// Has one end for each of `signed_hashes`, in the same order.
  ProposalNondeterministicData nondeterministic_data;
};

/// The hash that commits to a [`ProposalTxs`]:
///
/// ```text
/// sha256(cxs(DomainSeparator("ProposalTxs")) || cxs(ProposalTxsCommit))
/// ```
typedef SHA256Hash ProposalTxsHash; // #[rust(newtype)]

/// The preimage of [`ProposalTxsHash`]. Each hash in it is that of the
/// [`ChunkHashes`] of the field's XDR encoding.
///
/// Does not travel on network: a node makes it from a `ProposalTxs`.
struct ProposalTxsCommit {
  /// The version of this preimage, whose only value today is 0.
  ExtensionPoint ext;
  /// Commits to `ProposalTxs::signed_hashes`.
  SHA256Hash signed_hashes_hash;
  /// Commits to `ProposalTxs::nondeterministic_data`, its ends included.
  SHA256Hash nondeterministic_data_hash;
};

/// The preimage of a hash over bytes whose chunks can hash in parallel:
/// `sha256(cxs(DomainSeparator("ChunkHashes")) || cxs(ChunkHashes))`.
///
/// Does not travel on network: a node makes it from the bytes.
struct ChunkHashes {
  /// The SHA-256 of each `kConfigParamProposalTxsChunkBytes` of the bytes, in
  /// order. The last chunk may be shorter.
  SHA256Hash hashes<>;
};

/// A candidate block: header plus the transaction metadata needed to
/// re-execute it.
///
/// Does not travel on network: nodes reconstruct it from a `ConsensusValue`
/// and its `ProposalTxs`.
// #[rust(no_clone)]
struct Proposal {
  ProposalHeader header;
  ProposalTxs transactions;
};

typedef Proposal *OptProposal;

/// Summary of the previous finalized proposal, used by SCP leader selection.
///
/// Intentionally carries only the `ConsensusValueHash`: leader-election
/// pseudorandomness must not depend on transaction-payload availability.
struct PrevProposalSummary {
  ConsensusValueHash value_hash;
};

} // namespace hogd
