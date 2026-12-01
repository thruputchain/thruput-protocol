# Outbound queues

An outbound queue carries messages from this chain to a consumer that
verifies it as a light client: typically a contract on another chain that
checks this chain's headers. There is one queue per destination, and every
block header commits to all of them so that any one message has a short
proof.

This note is the specification. The types are in `outbound_queue.x`,
`event.x` and `header.x`; the syscall is `OutboundQueueInsert` in
`syscalls.yaml`.

Outbound queues are not the event system. An event tells software that
follows this chain what happened. A message in an outbound queue is for a
party that does not follow the chain and must be able to check, from a
header, that a contract sent it. Section 6 says how the two are kept apart.

## 1. Queues

A queue is named by an `OutboundQueueId`: 256 bits, by convention the chain
id of the destination its messages are for. The chain does not interpret the
id. Two ids name the same queue exactly when their 32 bytes are equal, and an
id that is a number is written big-endian.

A queue exists from the first message inserted under its id. No queue exists
at genesis, a queue is never removed, and a queue only grows: its entries are
numbered from 0 in the order they join it, an entry's number is its
`sequence`, and a sequence is never reused. Sequences are per queue, so a
consumer that follows one queue sees every message for it, in order, with no
gaps.

Any contract may insert into any queue. Each entry records the contract that
inserted it.

## 2. Inserting a message

`OutboundQueueInsert(queue, message)` appends `message` to the queue named
`queue`.

- The message is recorded with the address of the calling frame's contract as
  its `sender`. The chain supplies it, so a consumer can rely on it.
- `message` is at most `kMaxOutboundMessageLen` bytes, and a transaction
  inserts at most `kMaxOutboundMessagesPerTransaction` messages over all
  queues. The syscall returns `kSyscallErrorCodeInvalidSyscallInput` past
  either bound.
- An insert commits or is discarded with the storage writes of the frame that
  made it. A message from a frame that reverts or faults, or from a frame
  invoked by one, never reaches a queue, so only a transaction whose result
  is `ExecResultOK` inserts any.
- A message's sequence is assigned when the block closes. The syscall returns
  nothing, and the inserting transaction cannot learn the sequence.
- Nothing on chain reads a queue. There is no syscall to peek at one or
  consume from one, and an insert conflicts with nothing, so transactions
  that insert, into the same queue or different ones, still run in parallel.

A transaction's committed messages are its `TxEventLog::outbound_messages`, in
the order it inserted them.

## 3. Closing a block

When a block closes, its messages join their queues, after those of every
earlier block. Within one queue the block's messages are ordered

1. by the `TransactionHash` of the inserting transaction, compared as bytes;
2. within one transaction, by position in `TxEventLog::outbound_messages`.

A queue that receives its first message in this block is created by it.
Queues are kept in the order they were created; the queues one block creates
take their places after all earlier queues, in ascending order of id,
compared as bytes. A queue's place in that order is its index, counting
from 0, and never changes.

All of this is a function of the block's event logs and the parent block's
queues. Whatever computes it does not need the order in which the block's
transactions executed, and a transaction's messages to one queue stay in the
order it inserted them. The order of two transactions' messages within a
block carries no meaning.

## 4. The commitment

Both levels use the Merkle tree hash of RFC 6962 section 2.1, with SHA-256,
over a list of byte strings `d[0..n)`:

```text
root({})       = sha256("")
root({d})      = sha256(0x00 || d)
root(d[0..n))  = sha256(0x01 || root(d[0..k)) || root(d[k..n)))
```

where `k` is the largest power of two less than `n`.

- A queue's `root` is that hash over its entries in sequence order, each as
  XDR(`OutboundMessage`). With its `id` and its `length` it makes the queue's
  `OutboundQueueState`.
- The set's `root` is that hash over the queues in index order, each as
  XDR(`OutboundQueueState`). With `count`, the number of queues, it makes the
  `OutboundQueueSet`.

`ProposalHeader::outbound_queues` is the `OutboundQueueSet` at the end of the
block. A block that inserts nothing repeats its parent's.

Each queue's state covers the whole queue, not the block's own messages, so
that a light client need not follow every block. A header at or after the
block that inserted a message proves that message, so a consumer can check one
header and accept every message up to it, however many blocks they span. A
root per block would cost one header verification for each block that carries
a message.

A queue per destination keeps one destination's cost independent of the
others. A consumer's proofs grow with the length of its own queue and the
number of queues, not with the traffic to other destinations, and its
sequence numbers are its own.

The two encodings cannot be confused: XDR(`OutboundQueueState`) is always 76
bytes and XDR(`OutboundMessage`) is at least 80.

To extend a queue a node needs, for that queue, the roots of the complete
subtrees its `length` entries split into: one hash for each set bit of
`length`, at most 64. To update the set it needs the leaf hash of each queue.
All of it can be checked against a header. Making a message proof takes the
leaf hash of every entry of the queue, 32 bytes each. That is the business of
whatever serves proofs and is not state a validator needs.

## 5. Proofs

Both proofs use one check, `included(leaf, index, size, path, root)`, which is
RFC 9162 section 2.1.3.2:

1. Reject unless `index < size`.
2. Set `fn = index`, `sn = size - 1` and `r = sha256(0x00 || leaf)`.
3. For each hash `p` of `path`, in order:
   1. Reject if `sn == 0`.
   2. If `fn` is odd or `fn == sn`, set `r = sha256(0x01 || p || r)`; then, if
      `fn` is even, shift `fn` and `sn` right together until `fn` is odd or
      `fn` is 0. Otherwise set `r = sha256(0x01 || r || p)`.
   3. Shift `fn` and `sn` right by one.
4. Accept if `sn == 0` and `r == root`; reject otherwise.

A path alone does not fix the size of the tree it was made for, so `size` and
`root` must both come from something the verifier already trusts, never from
the prover.

**The queue.** An `OutboundQueueProof` carries a `queue` state, its `index`,
the `queue_count` it was made for and a `path`. Take an `OutboundQueueSet`
`{count, root}` from a header that is already trusted. Accept `queue` if
`queue_count == count`, `queue.id` is the queue being followed, and
`included(XDR(queue), index, count, path, root)`.

**The message.** An `OutboundMessageProof` carries a `message`, the
`queue_length` it was made for and a `path`. Given an accepted state `queue`,
accept `message` if `message.queue == queue.id`,
`queue_length == queue.length`, and
`included(XDR(message), message.sequence, queue.length, path, queue.root)`.

A consumer that has accepted a state of its queue can check any number of
messages against it without returning to the header. It needs a new
`OutboundQueueProof` only to move to a later header. Because a later state
extends an earlier one, it loses nothing by moving.

An accepted message shows that the contract `message.sender` inserted
`payload` into the queue `message.queue` and that it is entry
`message.sequence` there. The rest is the consumer's:

- It delivers each `sequence` at most once. The sequence is what tells apart
  two identical messages, and replaying a proof is otherwise free.
- It decides which senders it accepts. Any contract can insert into any queue.
- It interprets the payload. The chain adds no height or time; a sender that
  wants them in the message writes them into the payload.

## 6. Keeping it out of the way

Almost no contract should insert an outbound message. An event is the right
way to tell an indexer, a wallet or an application what happened, and it
costs the chain far less. The interface is arranged so that reaching a queue
is a deliberate act.

- It is a separate syscall, not a flag on `LogEvent`. A flag sits one
  argument away from every event a contract emits and costs nothing to copy
  from one call site to the next.
- Its name and description do not call it an event or a log, and `LogEvent`'s
  description does not point to it.
- `syscalls.yaml` marks it `special_purpose`. The generated reference lists
  such syscalls after all the others, under a warning, and puts the warning
  first in the syscall's own documentation.
- An SDK should not offer it in the interface a contract gets by default.
  Using it should take an explicit opt-in that names what it is for.
- The chain sets its price, as for every syscall. It should be priced as what
  it is, a write that every future header carries, and well above an event.
  The first message to a new id costs more still: it adds a queue that every
  node keeps for good.
- The bounds are small: `kMaxOutboundMessageLen` bytes and
  `kMaxOutboundMessagesPerTransaction` messages. A sender with more to say
  inserts a hash of it and delivers the rest out of band.
- It is `experimental`, so a chain may decline to offer it.

## 7. Test vectors

Hashes and encodings are hex. `aa…` stands for that byte repeated to 32
bytes. Queue ids are the numbers 1, 7 and 42, so the id of queue 42 is 31
zero bytes followed by `2a`.

With no queue, `count` is 0 and `root` is
`e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.

**Block 1** holds two transactions that insert messages:

- the transaction with hash `22…` inserts `"first"` into queue 1 and then
  `"second"` into queue 42, both from the contract `aa…`;
- the transaction with hash `11…` inserts an empty message into queue 1 from
  the contract `bb…`.

The transaction `11…` sorts first. Both queues are new, and queue 1 is created
before queue 42.

| Queue | Index | `sequence` | `sender` | `payload` | Leaf hash |
|---|---|---|---|---|---|
| 1 | 0 | 0 | `bb…` | (empty) | `4b4fae97aedbab9221df69024a09cf7208f80c1f8670a819c6bc44e3afdf83c9` |
| 1 | 0 | 1 | `aa…` | `6669727374` | `61d8d93e2be9f6f660c6383813f0a79ea49edeb940111a5e1e9a1befeca2afb3` |
| 42 | 1 | 0 | `aa…` | `7365636f6e64` | `c6fb892de6b0493108435fae67b489d4e7eaa28899fb8738185ad654dbe395e5` |

XDR of entry 1 of queue 1, the input of its leaf:

```text
00000000
0000000000000000000000000000000000000000000000000000000000000001
0000000000000001
aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
00000005 6669727374000000
```

Queue 1 has `length` 2 and `root`
`1458defbca7e0308af937bec7b4033f01e4c32d084ef40f8b7580b2690d8da70`. XDR of its
state, the input of its leaf in the set:

```text
00000000
0000000000000000000000000000000000000000000000000000000000000001
0000000000000002
1458defbca7e0308af937bec7b4033f01e4c32d084ef40f8b7580b2690d8da70
```

Queue 42 has `length` 1 and `root`
`c6fb892de6b0493108435fae67b489d4e7eaa28899fb8738185ad654dbe395e5`. The
block's header carries `count` 2 and `root`
`05563be5411153949715574e7e0d9c08316b643bdadf84db2693ae0ebd821f34`.

**Block 2** holds one transaction, with hash `33…`, that inserts `0102030405`
into queue 7 from `bb…` and then `"first"` into queue 1 from `aa…`. Queue 7 is
new and takes index 2, after queue 42. Queue 1 gains entry 2, with leaf hash
`29b1c368fe6b92edbcdc7e492088b77eaa139724a2b33eed36674663100852c2`, and now
has `length` 3 and `root`
`b1feed66e74eef99f9841cf8ef49f2b354b2d3febc639b4ffae95c4c50e98c72`.

The leaf hashes of the three queue states are, in index order,

```text
06819f61a046172c7deb1a12eb9f770c1ff6a3c97ac2e5a57afae1a49a24dac5
19bc24af319ff527c0ec3751809e7ca44e2c1629aed434b8aa4e6df83d092082
4df0fdb5cff2355fd43608defddbb2590494b488b368f0d8b7ac16271ffb480b
```

and the block's header carries `count` 3 and `root`
`0692e26c14cf15200d88d66a5341a4efcea1509884aa88616d9a95d690ea4864`.

Against that header, the `OutboundQueueProof` for queue 1 has `index` 0,
`queue_count` 3 and the path

```text
19bc24af319ff527c0ec3751809e7ca44e2c1629aed434b8aa4e6df83d092082
4df0fdb5cff2355fd43608defddbb2590494b488b368f0d8b7ac16271ffb480b
```

and the `OutboundMessageProof` for entry 1 of queue 1 has `queue_length` 3 and
the path

```text
4b4fae97aedbab9221df69024a09cf7208f80c1f8670a819c6bc44e3afdf83c9
29b1c368fe6b92edbcdc7e492088b77eaa139724a2b33eed36674663100852c2
```

The path for entry 2 of queue 1 is the single hash
`1458defbca7e0308af937bec7b4033f01e4c32d084ef40f8b7580b2690d8da70`, the root
queue 1 had after block 1.
