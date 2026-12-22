%#include "types.hh"
%#include "auth_claim.hh"
%#include "transaction.hh"
%#include "auth_token.hh"
%#include "invoke_flag.hh"
%#include "event.hh"
%#include "outbound_queue.hh"
%#include "syscall_error.hh"
%#include "transaction_trace.hh"

namespace hogd {

// An XDR-encoded AuthToken, left opaque so the node decodes it under the
// chain's max_auth_token_depth, as it does a token MintAuthToken mints. A
// struct rather than a typedef so a vector of them is its own C++ type, which
// hogd bounds at decode time; the encoding is the same as a bare opaque<>.
struct SerializedAuthToken {
  opaque bytes<>;
};

struct TransactionViewQuery {
  // The invocation to be queried
  Invocation invocation;

  // Context around the invocation
  ContractAddress *parent_address;
  AuthClaim auth_claim;
  SerializedAuthToken forwarded_tokens<>;
  InvokeFlagSet invoke_flags;

  // The block timepoint the view observes (GetBlockTimepoint). The executor
  // supplies no default. A value earlier than the timepoint of the committed
  // tip the view runs against is rejected as invalid input: no block could
  // follow that tip at an earlier time. The executing height is unaffected.
  TimePoint block_timepoint;

  // Intentionally not putting newly deployed contracts here, at least for now.
  // We do not want people flooding us with new contracts,
  // and new contracts start with empty state anyways -- this can be simulated locally.
  // This can be changed later, if we deem that necessary.
};

struct TransactionViewResult {
  // The result of the invocation
  InvocationFrameOutput output;

  GasAmount gas_consumed;

  TxEmittedEvent events<>;

  // One entry for each OutboundQueueInsert the invocation made that was not
  // discarded, as the event server receives them for a transaction. A view
  // commits nothing, so these are only what the invocation would send.
  OutboundMessage outbound_messages<>;

  // Full trace of this execution, set only by a local development node. Only
  // the executor fills it, so its recursion through child_trace is trusted.
  InvocationFrameTrace *trace;
};

enum TransactionViewStatus {
  Ok = 0,
  // Block was abandoned (sibling block committed) during view execution.
  // View operation should be retried later.
  Abandoned = 1,
  // Internal error; should not happen.
  InternalError = 2,

  // Invalid input: i.e. reentrance guard violation.  Deterministic, but the frame does not start,
  // so no frame output is produced.
  InvalidInput = 3,

  // Validation failure: supplied nondeterministic data is somehow invalid,
  // such as requesting a queue entry that is not present.
  NondeterministicDataValidationFailure = 4
};

union ExpectedViewResult switch (TransactionViewStatus status) {
case Ok:
  TransactionViewResult result;
case InvalidInput:
  SyscallErrorCode error_code;
case Abandoned:
case InternalError:
case NondeterministicDataValidationFailure:
  void;
};

} // namespace hogd

// Declares hogd's runtime decode bound on forwarded_tokens
// (x23::decode_limits), so every C++ decoder of it applies the same limit. It
// names the types, so it follows their definitions.
%#include "view_decode_limits.h"
