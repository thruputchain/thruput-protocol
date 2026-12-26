%#include "validator.hh"
%#include "proposal.hh"
%#include "consensus.hh"
%#include "parallel.hh"
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {

// #[rust(no_clone)]
struct CatchupBlock {
  ConsensusBasis consensus_basis;
  ParallelSignedTransactionBatch signed_transactions;
};

struct CatchupSpan {
  BlockHeight from_block_height;
  BlockHeight to_block_height; // not including
};

struct CatchupBlocksRequest {
  TimePoint timestamp;
  CatchupSpan spans<>;
};

// #[rust(untrusted)]
struct SignedCatchupBlocksRequest {
  ValidatorPublicInfo signer;
  Signature signature;
  CatchupBlocksRequest request;
};

// #[rust(no_clone)]
struct CatchupBlocksResult {
  TimePoint timestamp;
  CatchupBlock blocks<>;
};

// #[rust(untrusted)] #[rust(no_clone)]
struct SignedCatchupBlocksResult {
  ValidatorPublicInfo signer;
  Signature signature;
  CatchupBlocksResult result;
};

// Catchup service enables validators that are lagging behind SCP to recover a
// small number of missed blocks.
program Catchup
{
  version Catchup1
  {

    void catchup_null(void) = 0;

    SignedCatchupBlocksResult catchup_solicit(SignedCatchupBlocksRequest) =
    10;
  }
  = 1;
}
= 0x4321abcd;

} // namespace hogd
