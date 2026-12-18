// clang-format off

%#include "network.hh"
%#include "syscall_error.hh"
%#include "transaction_trace.hh"
%#include "types.hh"
%#include "view.hh"

namespace hogd
{
// clang-format on

/// Successful view payload returned by ViewGateway1::viewgateway_view.
///
/// The height is the committed snapshot height used for the full view
/// execution, not a post-execution tip sample. gas_consumed is
/// TransactionViewResult::gas_consumed for that execution.
struct ViewGatewayPayload {
  BlockHeight height;
  InvocationFrameOutput output;
  GasAmount gas_consumed;
  TxEmittedEvent events<>;
};

enum ViewGatewayOutcome {
  ViewGatewayOk = 0,

  // Raw view attempts returned Abandoned until the bounded service retry
  // budget was exhausted. Callers may retry the public view request later.
  ViewGatewayAbandoned = 1,

  // Server-side invariant failure or unavailable execution dependency.
  ViewGatewayInternalError = 2,

  // The request was rejected before any frame output existed: forwarded
  // tokens without a parent address or deeper than the network allows, a
  // block_timepoint earlier than the snapshot tip's, an invocation the
  // executor would not admit, or a root frame that failed on a syscall error
  // before it returned, aborted, or faulted. Deterministic for
  // the same request against the same state, so retrying does not help. The
  // error_code arm carries the SyscallErrorCode the executor reported.
  ViewGatewayInvalidInput = 3,

  // Returned only by viewgateway_view_traced, by an executor that is not a
  // local development node.
  ViewGatewayTracingUnavailable = 4
};

union ViewGatewayResult switch (ViewGatewayOutcome outcome)
{
case ViewGatewayOk:
  ViewGatewayPayload payload;
case ViewGatewayAbandoned:
  void;
case ViewGatewayInternalError:
  void;
case ViewGatewayInvalidInput:
  SyscallErrorCode error_code;
default:
  void;
};

enum ViewGatewayIntroOutcome {
  ViewGatewayIntroSuccess = 0,
  ViewGatewayIntroMismatchedProtocol = 1
};

// Independent simulations against one committed snapshot. Calls do not see
// each other's simulated writes, and each runs at its own block_timepoint.
// The trusted gateway applies operator request limits before dispatch. RPC
// message-size limits also bound decoding.
struct ViewGatewayBatchQuery {
  TransactionViewQuery calls<>;
  // Freshness floor only: reject an older snapshot without waiting or
  // requesting a refresh. Snapshot maintenance is shared across requests.
  BlockHeight *min_height;
  // Remaining work budget from receipt, including scheduling and retries.
  // Must be positive. Running calls remain gas-bounded.
  unsigned int budget_millis;
  // Maximum XDR-encoded ViewGatewayBatchResult, including events.
  // Must be positive; enforced while constructing the result.
  unsigned int max_response_bytes;
};

struct ViewGatewayBatchPayload {
  BlockHeight height;
  TransactionViewResult results<>;
};

struct ViewGatewayHeightUnavailable {
  BlockHeight requested;
  BlockHeight observed;
};

enum ViewGatewayBatchOutcome {
  ViewGatewayBatchOk = 0,
  ViewGatewayBatchInvalidRequest = 1,
  ViewGatewayBatchHeightUnavailable = 2,
  ViewGatewayBatchAbandoned = 3,
  ViewGatewayBatchDeadlineExceeded = 4,
  ViewGatewayBatchResponseTooLarge = 5,
  ViewGatewayBatchInternalError = 6
};

// Success contains exactly one ordered result per input call, all from height.
// Contract aborts and faults are per-call results. Other failures discard the
// whole attempt; abandoned batches retry as a group, never one call at a time.
union ViewGatewayBatchResult switch (ViewGatewayBatchOutcome outcome)
{
case ViewGatewayBatchOk:
  ViewGatewayBatchPayload payload;
case ViewGatewayBatchHeightUnavailable:
  ViewGatewayHeightUnavailable height_unavailable;
default:
  void;
};

// The view's payload and the full trace of its execution. Only the executor
// fills the trace, so its recursion through child_trace is trusted output.
struct ViewGatewayTracedPayload {
  ViewGatewayPayload view;
  InvocationFrameTrace trace;
};

union ViewGatewayTracedResult switch (ViewGatewayOutcome outcome)
{
case ViewGatewayOk:
  ViewGatewayTracedPayload payload;
case ViewGatewayInvalidInput:
  SyscallErrorCode error_code;
default:
  void;
};

// Executor-owned read-only invocation service used by public RPC gateways.
program ViewGateway
{
  version ViewGateway1
  {
    ViewGatewayIntroOutcome viewgateway_intro(ProtocolCommit) = 0;
    ViewGatewayResult viewgateway_view(TransactionViewQuery) = 1;
    ViewGatewayBatchResult viewgateway_view_batch(ViewGatewayBatchQuery) = 2;
    // viewgateway_view, also returning the execution's trace. Only a local
    // development node traces; other executors answer
    // ViewGatewayTracingUnavailable.
    ViewGatewayTracedResult viewgateway_view_traced(TransactionViewQuery) = 3;
  } = 1;
}
= 0x56475759;

} // namespace hogd
