// A read-only program every daemon can serve so thruput-ctl can ask what it is
// and where it stands.  This file imports no other .x file.

typedef opaque OperatorHash[32];  // always used optionally: absent, never short

typedef string OperatorShortText<32>;
typedef string OperatorText<64>;
typedef string OperatorDetail<256>;

// Closed by design: a new value needs a new program version.  A client that
// sees a value it doesn't know reports it as an error.
enum OperatorReadiness {
  OPERATOR_STARTING  = 0,  // not yet able to serve its role
  OPERATOR_READY     = 1,
  OPERATOR_NOT_READY = 2   // was ready and is not (see detail); unused by coordinators in Operator1
};

// A height this process reports.  Names are lowercase snake_case ASCII.
// A daemon may report names a client does not know; the client ignores them.
//
// Known names:
//   decided    Highest height consensus has decided: the higher of committed
//              and the highest externalized.
//   committed  Highest height committed, as this process sees it.
// Later daemons add their own names with no version bump.
struct OperatorPosition {
  OperatorText name;
  hyper height;              // >= 0
  // The block at that height, when known.  This is the same hash as the one
  // derived from the ConsensusValue at that height, so values compare across
  // sources.
  OperatorHash* block_hash;
};

struct OperatorStatus {
  // What part the process plays, not which implementation it is:
  // "coordinator", "scheduler", "db", ...  thruput-ctl checks it, so an
  // endpoint that points at the wrong daemon is caught.
  OperatorShortText role;
  OperatorText process_name;     // "chuckd", "coordinator", "hog-scheduler", ...
  OperatorText build_version;    // component release version
  OperatorText build_commit;     // source commit of this build
  OperatorShortText protocol_token;  // "hogp/..." (20 bytes); provenance only
  OperatorHash* network_hash;    // absent until the daemon knows it
  OperatorReadiness readiness;
  OperatorDetail readiness_detail;
  OperatorPosition positions<64>;
};

program Operator
{
  version Operator1
  {
    void operator_null(void) = 0;
    OperatorStatus operator_status(void) = 1;
  } = 1;
}
= 0x20000000;  // first allocation in the registry
