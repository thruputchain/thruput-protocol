// clang-format off
%#include "transaction.hh"
%#include "types.hh"

namespace hogd {
// clang-format on

/// A sequence of XDR-encoded items, cut into segments that can be encoded
/// and decoded in parallel.
///
/// `xdr` holds the segments back to back. Segment `i` is the XDR encoding of
/// `segment_tokens[i]` items, one after another, and takes the next
/// `segment_bytes[i]` bytes of `xdr`. The two arrays have the same length,
/// the number of segments, and `segment_bytes` adds up to the length of
/// `xdr`.
//
// A batch can hold a whole block's transactions, so Rust shares one, or a type
// that holds one, rather than clone it.
// #[rust(no_clone)]
struct ParallelBatch {
  /// The number of items in each segment.
  unsigned int segment_tokens<>;
  /// The number of bytes of `xdr` in each segment.
  unsigned int segment_bytes<>;
  /// The segments, back to back.
  opaque xdr<>;
};

typedef ParallelBatch ParallelSignedTransactionBatch;  // #[rust(newtype)] #[rust(no_clone)]

} // namespace hogd
