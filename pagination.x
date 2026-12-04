// clang-format off

%#include "types.hh"

namespace hogd
{
// clang-format on

/// Direction to walk a paginated stream.
enum IterationOrder {
  IterationOrderAscending = 0,
  IterationOrderDescending = 1
};

/// Where to begin iteration on the initial call.  Independent of
/// `IterationOrder`; combinations that run off the end of the range
/// (AnchorAtEnd with IterationOrderAscending, AnchorAtBeginning with
/// IterationOrderDescending) return empty, because there is nothing
/// past that end to iterate toward.
enum BlockAnchorKind {
  AnchorAtBeginning = 0,   // oldest block the indexer still retains
  AnchorAtEnd = 1,         // highest block the indexer has processed
  AnchorAtHeight = 2       // caller-specified
};

union BlockAnchor switch (BlockAnchorKind kind) {
case AnchorAtBeginning:
case AnchorAtEnd:
  void;
case AnchorAtHeight:
  BlockHeight height;
};

/// Maximum size of a PaginationCursor, in bytes.  Cursors are
/// server-authored and encode far below this; servers must never emit
/// a longer one.
const kMaxPaginationCursorBytes = 256; // #[rust(const=u32)]

/// Opaque pagination cursor authored by the server.  Clients pass
/// back whatever they received in the previous response's `cursor`
/// field to continue pagination.  The encoding is a server-side
/// implementation detail and may change between versions; it begins
/// with a server-defined version word so stale cursors fail cleanly
/// rather than being silently misinterpreted.
///
/// Bounded at the wire by kMaxPaginationCursorBytes, so an oversized
/// cursor is rejected during XDR deserialization, before an owning
/// buffer is materialized.
typedef opaque PaginationCursor<kMaxPaginationCursorBytes>;

} // namespace hogd
