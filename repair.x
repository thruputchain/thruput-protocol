// clang-format off
%#include "bristlecone.hh"
%#include "catchup.hh"
%#include "consensus.hh"
%#include "validator.hh"
%#include "proposal.hh"
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

// missing transactions (v2)

struct MissingTxs {
  SignedTransactionHash signed_tx_hashes<>;
  ConsensusValue consensus_value;
};

// #[rust(untrusted)]
struct SignedMissingTxs {
  ValidatorID signer;
  Signature signature;
  MissingTxs missing_txs;
};

struct RepairedTxs {
  SignedTransaction txs<>;
};

// #[rust(untrusted)]
struct SignedRepairedTxs {
  Signature signature;
  RepairedTxs repaired_txs;
};

// missing proposal structures (v2)

struct MissingProposal {
  BlockHeight block_height;
  ConsensusValueHash value_hash;
};

// #[rust(untrusted)]
struct SignedMissingProposal {
  ValidatorID signer;
  Signature signature;
  MissingProposal missing_proposal;
};

struct RepairedProposal {
  ConsensusBasis *basis;
};

// #[rust(untrusted)]
struct SignedRepairedProposal {
  Signature signature;
  RepairedProposal repaired_proposal;
};

// missing slot structures (v2)

struct MissingSlot {
  unsigned hyper slot;
};

// #[rust(untrusted)]
struct SignedMissingSlot {
  ValidatorID signer;
  Signature signature;
  MissingSlot missing_slot;
};

// The envelopes the answering node archived at the slot, in no particular
// order, and the quorum sets their votes were bound to, each once, in no
// particular order. A vote binds to the quorum set it names by hash, which
// the asking node may no longer know once the vote's signer has moved to
// another quorum set.
struct RepairedSlot {
  BristleconeEnvelopes envelopes;
  WireBristleconeQuorumSet quorum_sets<kBristleconeMaxSlotQuorumSets>;
};

// #[rust(untrusted)]
struct SignedRepairedSlot {
  Signature signature;
  RepairedSlot repaired_slot;
};

// missing block structures (v2)

struct MissingBlocks {
  CatchupSpan spans<>;
};

// #[rust(untrusted)]
struct SignedMissingBlocks {
  ValidatorID signer;
  Signature signature;
  MissingBlocks missing_blocks;
};

struct RepairedBlocks {
  CatchupBlock blocks<>;
};

// #[rust(untrusted)]
struct SignedRepairedBlocks {
  Signature signature;
  RepairedBlocks repaired_blocks;
};

program Repair
{
  version Repair2
  {

    void repair_null(void) = 0;

    RepairedTxs repair_missing_txs(SignedMissingTxs) =
    10;

    RepairedProposal repair_missing_proposal(SignedMissingProposal) = 20;

    RepairedSlot repair_missing_slot(SignedMissingSlot) = 30;

    RepairedBlocks repair_missing_blocks(SignedMissingBlocks) = 40;
  }
  = 2;
}
= 0x2233cccc;

} // namespace hogd
