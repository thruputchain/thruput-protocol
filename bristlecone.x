// clang-format off
%#include "types.hh"
%#include "validator.hh"

namespace bristlecone {
// clang-format on

// The SHA-256 hash of a BristleconeQuorumSet's XDR encoding, which names
// a quorum set. An inner set is named the same way, by its own encoding:
// leader election ranks inner sets by that hash.
typedef opaque BristleconeQuorumSetHash[32];

typedef unsigned int BristleconeCount;

// A slot number (aka height). Voting starts at slot 0. Slot -1 is the
// implicit genesis slot: it is never voted on, but slot 0 names it as its
// parent, so slots are signed.
typedef hyper BristleconeSlot;

// The most bytes a value has. An encoded ConsensusValue must fit.
const kBristleconeMaxValueBytes = 2048; // #[rust(const=u32)]

typedef opaque BristleconeValue<kBristleconeMaxValueBytes>;
typedef BristleconeValue BristleconeValues<>;
typedef BristleconeValue *BristleconeOptValue;

// A leader proposal for the note's slot: the proposed value and the slot
// whose value it hash-chains onto.
struct BristleconeProposal {
  BristleconeSlot parent_slot;
  BristleconeValue value;
};

// The statement of a SAFE vote: the note's slot holds this value, with this
// parent slot.
struct BristleconeSafeStatement {
  BristleconeSlot parent_slot;
  BristleconeValue value;
};

// The statement of a TIMELY vote: with a value, the note's slot is timely and
// holds this value; without one, it is not timely.
struct BristleconeTimelyStatement {
  BristleconeOptValue value;
};

// The federated-voting phase of a vote: the sender votes for the statement,
// or accepts it.
enum BristleconeVoteType {
  BRISTLECONE_VOTE = 0,
  BRISTLECONE_ACCEPT = 1
};

struct BristleconeSafeVote {
  // The hash of the sender's quorum set (BristleconeQuorumSet) for this vote.
  BristleconeQuorumSetHash qset_hash;
  BristleconeSafeStatement statement;
  BristleconeVoteType vote;
};

struct BristleconeTimelyVote {
  // The hash of the sender's quorum set (BristleconeQuorumSet) for this vote.
  BristleconeQuorumSetHash qset_hash;
  BristleconeTimelyStatement statement;
  BristleconeVoteType vote;
};

// The three kinds of envelope: a proposal, a SAFE vote, and a TIMELY vote.
enum BristleconeContentType {
  BRISTLECONE_PROPOSAL = 0,
  BRISTLECONE_SAFE_VOTE = 1,
  BRISTLECONE_TIMELY_VOTE = 2
};

union BristleconeContent switch (BristleconeContentType content_type)
{
case BRISTLECONE_PROPOSAL:
  BristleconeProposal proposal;
case BRISTLECONE_SAFE_VOTE:
  BristleconeSafeVote safe_vote;
case BRISTLECONE_TIMELY_VOTE:
  BristleconeTimelyVote timely_vote;
};

// The signed payload of an envelope.
struct BristleconeNote {
  // The sending party.
  ValidatorID party;
  // The slot the content applies to.
  BristleconeSlot slot;
  BristleconeContent content;
};

// #[rust(untrusted)]
struct BristleconeEnvelope {
  BristleconeNote note;
  // The sending party's signature over the XDR encoding of the note.
  Signature signature;
};

// The most envelopes a slot's backfill answer (RepairedSlot) carries, most of
// them at two slots. The kernel keeps at most 5 per correct party at a slot: a
// proposal, and a vote and accept in SAFE and TIMELY.
const kBristleconeMaxSlotEnvelopes = 16384; // #[rust(const=u32)]

typedef BristleconeEnvelope BristleconeEnvelopes<kBristleconeMaxSlotEnvelopes>; // #[rust(untrusted)]

// The most quorum sets a slot's backfill answer carries: as many as the
// validators a node knows (kBristleconeMaxKnownValidators), each of which
// may vote under a quorum set of its own.
const kBristleconeMaxSlotQuorumSets = 1000; // #[rust(const=u32)]

// A quorum set as it is held, stored and hashed, not as it is sent: a
// threshold over its parties and inner sets. It is recursive and its lists
// are unbounded, so peers never send it: a peer sends a
// WireBristleconeQuorumSet, which a receiver checks and converts to this
// form, node for node, before it hashes or stores it.
struct BristleconeQuorumSet {
  BristleconeCount threshold;
  ValidatorID parties<>;
  BristleconeQuorumSet inner_sets<>;
};

// The most nodes a quorum set has: the set itself and every inner set at
// any depth.
const kBristleconeMaxQuorumSetNodes = 100; // #[rust(const=u32)]

// The most parties a quorum set names, over all its nodes.
const kBristleconeMaxQuorumSetParties = 1000; // #[rust(const=u32)]

// A node of a quorum set as it is sent: a threshold over its parties and
// inner sets, and how many of each it has.
struct WireBristleconeQuorumSetNode {
  BristleconeCount threshold;
  BristleconeCount num_parties;
  BristleconeCount num_inner_sets;
};

// A quorum set as it is sent: its nodes in pre-order (the set, then each of
// its inner sets in turn, each laid out the same way) and the parties of
// every node, in the same order. The set whose node A has the party p and
// the inner sets B and C, where B has the parties q and r and the inner set
// D with the party s, and C has the party t, has, with each node as
// (num_parties, num_inner_sets),
//   nodes:   [A (1, 2), B (2, 1), D (1, 0), C (1, 0)]
//   parties: [p, q, r, s, t]
// It is a quorum set only if the root's subtree, read this way, ends
// exactly at the end of the nodes, and the parties counted are exactly the
// parties listed. It converts to the BristleconeQuorumSet with the same
// nodes, parties and order, whose encoding is the one hashed.
struct WireBristleconeQuorumSet {
  WireBristleconeQuorumSetNode nodes<kBristleconeMaxQuorumSetNodes>;
  ValidatorID parties<kBristleconeMaxQuorumSetParties>;
};

typedef BristleconeQuorumSet *BristleconeOptQuorumSet;

// An envelope as a validator keeps it in its own consensus snapshot: with
// the quorum set its vote names by hash. A proposal names none. Never sent:
// a validator reads it back only from its own store.
struct BristleconeStoredEnvelope {
  BristleconeEnvelope envelope; // #[rust(untrusted)]
  BristleconeOptQuorumSet quorum_set;
};

} // namespace bristlecone
