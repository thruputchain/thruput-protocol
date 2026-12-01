// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// Binary Merkle tree over a list of byte strings (RFC 6962, SHA-256):
//
//   root({})      = sha256("")
//   root({d})     = sha256(0x00 || d)
//   root(d[0..n)) = sha256(0x01 || root(d[0..k)) || root(d[k..n)))
//
// with k the largest power of two less than n.

typedef SHA256Hash MerkleTreeRoot; // #[rust(newtype)]

const kMaxMerklePathLen = 64;

/// RFC 6962 audit path for leaf `leaf_index` of a tree of `tree_size` leaves,
/// checked as in RFC 9162 section 2.1.3.2. Against a trusted root it shows
/// the leaf is in the tree; it shows where only if the size is trusted too.
struct MerkleInclusionProof {
  unsigned hyper leaf_index;
  unsigned hyper tree_size;
  SHA256Hash path<kMaxMerklePathLen>;
};

} // namespace hogd
