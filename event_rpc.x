%#include "consensus.hh"
%#include "db_conflict.hh"
%#include "event.hh"
%#include "outbound_queue.hh"
%#include "rpc_types.hh"
%#include "transaction.hh"

namespace hogd {

/// One transaction's entry in its block's events file, already encoded, so the
/// event server stores and commits to it without decoding it.
struct EncodedTxEvent {
  /// XDR(TxEventLog) followed by XDR(ProposedTransaction).
  opaque bytes<kMaxEventsFileBytes>;
  /// The length of XDR(TxEventLog), whose first 32 bytes are the tx_hash.
  unsigned int event_log_length;
  /// The length of XDR(SignedTransaction), which comes next. The rest of
  /// `bytes` is XDR(NondeterministicProposalData).
  unsigned int signed_tx_length;
};

program EventExecutor
{
  version EventExecutor1
  {
    void eventexecutor_null(void) = 0;

    // Called when executor opens a block - increments executor handle count
    RPCError eventexecutor_open_block(BlockID) = 31;

    // Called when executor closes its handle to a block - decrements count
    RPCError eventexecutor_close_block(BlockID) = 32;

    // Best-effort report that a transaction was excluded from the proposal:
    // it failed nondeterministically during 2-phase commit, or the executor
    // refused one of its contract attachments. The event server places this
    // in a bounded best-effort mailbox for the indexer to pull; it touches no
    // per-block state (this attempt will never commit, so it has no place in
    // the commit pipeline). The executor sends fire-and-forget and ignores
    // the result.
    RPCError eventexecutor_report_tx_failure(TransactionHash,
                                             TxFailureDiagnostic) = 33;

    // A transaction should not call this more than once
    // We don't technically need the transaction ID here;
    // however, this will help later with tracing RPC calls through the system,
    // and helps in testing.
    //
    // The EncodedTxEvent carries the full transaction body (signed_tx +
    // nondeterministic data) so the event server can forward bodies to the
    // indexer alongside the event log.  In proposal mode the executor assembles
    // the ProposedTransaction from the transaction it executed and the data it
    // produced; in validation mode it is the ProposedTransaction it was given.
    //
    // The OutboundMessageBatch is the transaction's outbound messages: one
    // entry for each OutboundQueueInsert that was not discarded. The event
    // server collects them for the block's outbound tree, which holds each
    // message once (see OutboundHash), so the batch may repeat one.
    //
    // Fails with kRPCUnrecoverable if the lengths in the EncodedTxEvent do not
    // fit its bytes. The event server does not check the encoding itself.
    RPCError eventexecutor_emit_event(BlockID, TransactionID, EncodedTxEvent,
                                      OutboundMessageBatch) = 30;
  } = 1;
} = 0x8aa81224;

/// The roots the event server computes when a block closes.
struct EventBlockRoots {
  /// Root of the block's events trie: `ProposalHeader::events_hash`.
  EventsHash events_hash;
  /// Root of the block's outbound tree: `ProposalHeader::outbound_hash`.
  OutboundHash outbound_hash;
};

union EventBlockResult switch (RPCError error) {
case kRPCNone:
  EventBlockRoots roots;
default:
  void;
};

program EventSched
{
  version EventSched1
  {
    void eventsched_null(void) = 0;

    RPCError eventsched_open_block(BlockID) = 10;
    EventBlockResult eventsched_close_block(BlockID, BlockHeight) = 30;
    // Called after finalization. Durably publishes the event/indexer record;
    // the record becomes pullable as soon as this call succeeds, even if the
    // local database commit running alongside it has not completed yet.
    RPCError eventsched_commit_block(BlockID, ConsensusValue) = 31;
    RPCError eventsched_abandon_block(BlockID) = 40;
  } = 1;
} = 0x8aa81226;

} // namespace hogd
