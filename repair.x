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

// The transactions of the MissingTxs it answers, in its order.
// #[rust(untrusted)]
struct RepairedTxs {
  SignedTransaction txs<>;
};

// #[rust(untrusted)]
struct SignedRepairedTxs {
  Signature signature;
  RepairedTxs repaired_txs; // #[rust(untrusted)]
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

// The basis of the MissingProposal it answers, if the answering node has it.
// #[rust(untrusted)] #[rust(no_clone)]
struct RepairedProposal {
  ConsensusBasis *basis;
};

// #[rust(untrusted)] #[rust(no_clone)]
struct SignedRepairedProposal {
  Signature signature;
  RepairedProposal repaired_proposal; // #[rust(untrusted)]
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

// The envelopes the answering node archived at the slot and at its latest
// commit above it, and its own acceptances of TIMELY with a value above both,
// in no particular order (see bristlecone's simplex/doc/BACKFILL.md).
struct RepairedSlot {
  BristleconeEnvelopes envelopes;
};

// #[rust(untrusted)]
struct SignedRepairedSlot {
  Signature signature;
  RepairedSlot repaired_slot;
};

// missing block structures (v2)

// The most spans a block request names. Each covers at least one height, and a
// catchup asks for at most this many heights at a time.
const kRepairMaxBlockSpans = 1000; // #[rust(const=u32)]

// Its spans ascend, none empty, each from_block_height above the previous span's
// to_block_height, so that they name each height once.
struct MissingBlocks {
  CatchupSpan spans<kRepairMaxBlockSpans>;
};

// #[rust(untrusted)]
struct SignedMissingBlocks {
  ValidatorID signer;
  Signature signature;
  MissingBlocks missing_blocks;
};

// Blocks at heights that the MissingBlocks it answers names, at most one at
// each, in no particular order.
// #[rust(untrusted)] #[rust(no_clone)]
struct RepairedBlocks {
  CatchupBlock blocks<>;
};

// #[rust(untrusted)] #[rust(no_clone)]
struct SignedRepairedBlocks {
  Signature signature;
  RepairedBlocks repaired_blocks; // #[rust(untrusted)]
};

// missing consensus value structures (v2)

// The most values a request asks for, and so the most a reply holds.
const kRepairMaxValues = 1000; // #[rust(const=u32)]

// Asks for the value at block_height that hashes to value_hash, then its
// ancestors: max_values in all, from 1 to kRepairMaxValues.
struct MissingValues {
  BlockHeight block_height;
  ConsensusValueHash value_hash;
  unsigned int max_values;
};

// #[rust(untrusted)]
struct SignedMissingValues {
  ValidatorID signer;
  Signature signature;
  MissingValues missing_values;
};

// Newest first, each the parent of the one before it. Fewer than max_values if
// the answering node has no more, none if it does not have the first.
// #[rust(untrusted)]
struct RepairedValues {
  ConsensusValue values<kRepairMaxValues>;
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

    RepairedValues repair_missing_values(SignedMissingValues) = 50;
  }
  = 2;
}
= 0x2233cccc;

} // namespace hogd
