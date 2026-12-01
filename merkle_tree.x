// clang-format off
%#include "types.hh"

namespace hogd {
// clang-format on

// A binary Merkle tree over a list of byte strings, and the proof that one
// of them is in it. Nothing here depends on what the byte strings are:
// whatever commits to a list with this tree says what its leaves encode.
// docs/merkle-tree.md gives the check and test vectors.

/// The root of a binary Merkle tree over a list of leaves, each a byte
/// string: the Merkle tree hash of RFC 6962 section 2.1, with SHA-256.
///
/// ```text
/// root({})       = sha256("")
/// root({d})      = sha256(0x00 || d)
/// root(d[0..n))  = sha256(0x01 || root(d[0..k)) || root(d[k..n)))
/// ```
///
/// where `k` is the largest power of two less than `n`.
///
/// The leaves are in order, and the root commits to the order. It does not
/// by itself say how many leaves it covers, so whatever carries one of these
/// carries the number of leaves beside it.
typedef SHA256Hash MerkleTreeRoot; // #[rust(newtype)]

/// Most hashes a [`MerkleInclusionProof`] may carry: the depth of a tree of
/// 2^64 leaves, the most `tree_size` can count.
const kMaxMerklePathLen = 64;

/// Shows that a leaf is at position `leaf_index` in a tree of `tree_size`
/// leaves.
///
/// It carries neither the leaf nor the root. The verifier supplies the leaf's
/// bytes, and takes a [`MerkleTreeRoot`] and the number of leaves it covers
/// from something it already trusts; the proof applies only if that number
/// is `tree_size`. Neither may come from the prover: a path does not fix the
/// size of the tree it was made for.
///
/// `path` is the RFC 6962 audit path for the leaf: the root of the sibling
/// subtree at each level, from the leaf's own sibling up to the child of the
/// root. It holds at most `ceil(log2(tree_size))` hashes, and none when
/// `tree_size` is 1.
struct MerkleInclusionProof {
  /// The leaf's position in the list, counting from 0.
  unsigned hyper leaf_index;

  /// The number of leaves in the tree the proof was made for.
  unsigned hyper tree_size;

  SHA256Hash path<kMaxMerklePathLen>;
};

} // namespace hogd
