// clang-format off
%#include "validator.hh"
%#include "transaction.hh"
%#include "types.hh"
%#include "header.hh"

namespace hogd {
// clang-format on

/// The most transactions a block may hold.
const kMaxBlockTransactions = 1000000; // #[rust(const=u32)]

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
  SignedTransactionHash signed_hash<kMaxBlockTransactions>;

  /// Each entry records the proposer's nondeterministic choices for the
  /// transaction at the same position in `signed_hash`. Validators replay
  /// those choices to reproduce the header outputs exactly. The two lists
  /// must have the same length.
  NondeterministicProposalData nondeterministic_data<kMaxBlockTransactions>;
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
