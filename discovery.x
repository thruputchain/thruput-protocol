%#include "network.hh"
%#include "scp.hh"
%#include "types.hh"
%#include "validator.hh"

namespace hogd {

struct BristleconeQuorumSetSnapshot {
  TimePoint timestamp;
  WireBristleconeQuorumSet quorum_set;
};

// #[rust(untrusted)]
struct BristleconeSignedQuorumSetSnapshot {
  ValidatorPublicInfo signer;
  Signature signature;
  BristleconeQuorumSetSnapshot quorum_set_snapshot;
};

struct BristleconeValidatorInfoSnapshot {
  TimePoint timestamp;
  ValidatorPublicInfo validator;
};

// #[rust(untrusted)]
struct BristleconeSignedValidatorInfoSnapshot {
  ValidatorPublicInfo signer;
  Signature signature;
  BristleconeValidatorInfoSnapshot validator_snapshot;
};

// The most validators a discovery snapshot describes. Both lists are in no
// particular order.
const kBristleconeMaxKnownValidators = 1000; // #[rust(const=u32)]

struct BristleconeKnownQuorumSets {
  BristleconeSignedQuorumSetSnapshot quorum_set_snapshots<kBristleconeMaxKnownValidators>; // #[rust(untrusted)]
  BristleconeSignedValidatorInfoSnapshot validator_snapshots<kBristleconeMaxKnownValidators>; // #[rust(untrusted)]
};

program Discovery
{
  version Discovery2
  {

    void discovery_null(void) = 0;

    BristleconeKnownQuorumSets discovery_update_quorums(BristleconeKnownQuorumSets) = 10;
  }
  = 2;
}
= 0x3eef0707;

} // namespace hogd
