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

/// A transaction of a proposal, and where its nondeterministic data ends.
struct ProposalTx {
  /// Identifies an exact signed transaction encoding.
  SignedTransactionHash signed_hash;
  /// The end of this transaction's bytes in `ProposalTxs::nondeterministic_data`.
  /// They start where the previous transaction's end, or at 0 for the first.
  unsigned int nondeterministic_data_end;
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

  /// The positions of the transactions impose no execution order. The ends
  /// never decrease, and the last is the length of `nondeterministic_data`.
  ProposalTx txs<kMaxBlockTransactions>;

  /// Each transaction's XDR-encoded `NondeterministicProposalData`, back to
  /// back, for validators to replay. A default value must take no bytes.
  opaque nondeterministic_data<kMaxNondeterministicDataBytes>;
};

/// The hash that commits to a [`ProposalTxs`]:
///
/// ```text
/// sha256(cxs(DomainSeparator("ProposalTxs")) || cxs(ProposalTxsCommit))
/// ```
typedef SHA256Hash ProposalTxsHash; // #[rust(newtype)]

/// The preimage of [`ProposalTxsHash`]. The chunks can hash in parallel.
///
/// Does not travel on network: a node makes it from a `ProposalTxs`.
struct ProposalTxsCommit {
  /// The version of this preimage, whose only value today is 0.
  ExtensionPoint ext;
  /// The SHA-256 of each `kConfigParamProposalTxsChunkBytes` bytes of the
  /// XDR-encoded `ProposalTxs`, in order. The last chunk may be shorter.
  SHA256Hash chunk_hashes<>;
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
