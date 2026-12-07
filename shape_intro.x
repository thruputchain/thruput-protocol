// clang-format off

namespace hogd
{
// clang-format on

// Shape-digest introduction, shared by the gateway-facing programs
// (SchedGateway, DbGateway, ViewGateway, IndexerBlockExplorer).  A gateway
// sends the digests of the procedures it will call; the server accepts them
// or names the mismatches.  See program-digests.json for the digest values.

typedef opaque ShapeDigest[32]; // #[rust(newtype)] #[rust(no_debug)]

struct ProcedureShape
{
  unsigned int procedure;
  ShapeDigest digest;
};

typedef ProcedureShape ProcedureShapeList<64>;

struct ShapeMismatch
{
  unsigned int procedure;
  ShapeDigest client_digest;
  ShapeDigest *server_digest; // absent: server does not serve the procedure
};

enum ShapeIntroOutcome
{
  SHAPE_INTRO_ACCEPTED = 0,
  SHAPE_INTRO_MISMATCHED = 1
};

union ShapeIntroResult switch (ShapeIntroOutcome outcome)
{
case SHAPE_INTRO_ACCEPTED:
  void;
case SHAPE_INTRO_MISMATCHED:
  ShapeMismatch mismatches<64>;
};

} // namespace hogd
