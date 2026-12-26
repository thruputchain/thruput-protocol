// clang-format off
%#include "validator.hh"
%#include "parallel.hh"
%#include "transaction.hh"
%#include "types.hh"
%#include "header.hh"

namespace hogd {
// clang-format on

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
  ParallelSignedTransactionHashBatch signed_hash;

  /// Each entry records the proposer's nondeterministic choices for the
  /// transaction at the same position in `signed_hash`. Validators replay
  /// those choices to reproduce the header outputs exactly.
  ParallelNondeterministicProposalDataBatch nondeterministic_data;
};

/// Compatibility commitment over `ProposalTxs`.
///
/// This is not SHA-256 of the complete canonical XDR, so that the segments of
/// the two batches can hash in parallel. It is
///
/// ```text
/// sha256(cxs(DomainSeparator("ProposalTxs")) || cxs(ProposalTxsCommit))
/// ```
///
/// of the [`ProposalTxsCommit`] made from the `ProposalTxs`.
typedef SHA256Hash ProposalTxsHash; // #[rust(newtype)]

/// The preimage of [`ProposalTxsHash`], the hash that commits to a
/// [`ProposalTxs`]. As for the other hashes that use a `DomainSeparator` (see
/// preimage.x), the separator comes before it:
///
/// ```text
/// sha256(cxs(DomainSeparator("ProposalTxs")) || cxs(ProposalTxsCommit))
/// ```
///
/// `DomainSeparator("ProposalTxs")` has an `ext` of 0 and the bytes of the
/// name as its `domain_separator`. That `ext` belongs to the separator, which
/// every use of the type shares, and is not the version of this hash: the
/// `ext` of this struct is.
///
/// The struct holds, in place of each of the two batches, the hash that
/// commits to that batch, given at [`BatchCommit`] in parallel.x. Those two
/// hashes are all it takes from the batches of the `ProposalTxs`.
///
/// Does not travel on network: a node makes it from a `ProposalTxs` to hash
/// it.
struct ProposalTxsCommit {
  /// The version of this preimage, whose only value today is 0. It follows
  /// the `ext` of the `ProposalTxs`: a revision that gives that `ext` a
  /// second value gives this one the matching value, so that the hash
  /// commits to the version of the `ProposalTxs`.
  ExtensionPoint ext;
  /// The hash that commits to the `signed_hash` batch.
  SHA256Hash signed_hash_hash;
  /// The hash that commits to the `nondeterministic_data` batch.
  SHA256Hash nondeterministic_data_hash;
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
