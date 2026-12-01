# The outbound queue

This note specifies what a block commits to about its transactions' output, and
the outbound queue: the one part of that output with a short proof. The types
are in `outbound_queue.x`, `event.x` and `header.x`; the syscall is
`OutboundQueueInsert` in `syscalls.yaml`.

## 1. Two commitments

A `ProposalHeader` commits to what its block's transactions produced in two
fields.

| Field | Covers | Form | Proof of one entry |
|---|---|---|---|
| `events_hash` | Every transaction's `TxEventLog`: result, root output, gas, events, outbound messages | Set hash (LtHash16, then SHA-256) | None shorter than the block's whole set |
| `outbound_queue` | Every outbound message since genesis | Merkle tree (RFC 6962), root and length | At most `ceil(log2(length))` hashes |

Nearly everything a block produces is read by software that follows the chain
and holds whole blocks: validators, which re-execute, and indexers, which can
recompute `events_hash` from a block's event logs and compare. A set hash
serves both. It is computed in one pass, in any order and on any number of
threads, where a Merkle trie over the same data is built every block to offer
proofs that no one requests.

`events_hash` is defined at `EventsHash` in `types.x` and its elements at
`TxEventLog` in `event.x`. For a block with no transactions it is the SHA-256
of 2048 zero bytes,
`e5a00aa9991ac8a5ee3109844d84a55583bd20572ad3ffcd42792f3c36b183ad`.

A proof matters only to a party that does not follow the chain: a light
client, typically a contract on another chain that checks this chain's
headers. What such a party must be told goes in the outbound queue, and
nothing else does.

## 2. Inserting a message

`OutboundQueueInsert(message)` appends `message` to the queue.

- The message is recorded with the address of the calling frame's contract as
  its `sender`. The chain supplies it, so a consumer can rely on it.
- `message` is at most `kMaxOutboundMessageLen` bytes, and a transaction
  inserts at most `kMaxOutboundMessagesPerTransaction` messages. The syscall
  returns `kSyscallErrorCodeInvalidSyscallInput` past either bound.
- An insert commits or is discarded with the storage writes of the frame that
  made it. A message from a frame that reverts or faults, or from a frame
  invoked by one, never reaches the queue, so only a transaction whose result
  is `ExecResultOK` inserts any.
- A message's position in the queue is assigned when the block closes. The
  syscall returns nothing, and the inserting transaction cannot learn the
  position.
- Nothing on chain reads the queue. There is no syscall to peek at it or
  consume from it, and an insert conflicts with nothing, so transactions that
  insert still run in parallel.

A transaction's committed messages are its `TxEventLog::outbound_messages`, in
the order it inserted them. `events_hash` therefore commits to which
transaction inserted which message.

## 3. The queue

The chain has one outbound queue. It is empty at genesis, it only grows, and
its entries are numbered from 0 in the order they join it: an entry's number
is its `sequence`, which is never reused.

A block's messages join the queue when the block closes, after those of every
earlier block, in this order:

1. by the `TransactionHash` of the inserting transaction, compared as bytes;
2. within one transaction, by position in `TxEventLog::outbound_messages`.

That order is a function of the block's event logs alone. Whatever computes it
needs neither the order in which the block's transactions executed nor
anything else about the block, and a transaction's messages stay in the order
it inserted them. The order of two transactions' messages within a block
carries no meaning.

An entry is an `OutboundMessage`: its `sequence`, its `sender` and its
`payload`. Two messages with the same sender and payload are two entries with
different sequences.

## 4. The commitment

The queue's root is the Merkle tree hash of RFC 6962 section 2.1, with
SHA-256, over the entries in sequence order, the input for each being its XDR
encoding:

```text
root({})       = sha256("")
root({m})      = sha256(0x00 || XDR(m))
root(m[0..n))  = sha256(0x01 || root(m[0..k)) || root(m[k..n)))
```

where `k` is the largest power of two less than `n`.

`ProposalHeader::outbound_queue` is the `OutboundQueueState` at the end of the
block: `length`, the number of entries since genesis, and `root`, the root
over all of them. A block that inserts nothing repeats its parent's state.

The state covers the whole queue, not the block's own messages, so that a
light client need not follow every block. A header at or after the block that
inserted a message proves that message, so a consumer can check one header
and accept every message up to it, however many blocks they span. A root per
block would cost one header verification for each block that carries a
message.

A node extends the queue from the roots of the complete subtrees that `length`
entries split into: one hash for each set bit of `length`, at most 64. Those
hashes can be checked against a header, since folding them from the smallest
subtree to the largest gives `root`. Making a proof takes the leaf hash of
every entry, 32 bytes each. That is the business of whatever serves proofs and
is not state a validator needs.

## 5. Proofs

An `OutboundMessageProof` carries a `message`, the `queue_length` it was made
for, and `path`: the RFC 6962 audit path for leaf `message.sequence` in a tree
of `queue_length` leaves, leaf-most hash first.

To check one, take an `OutboundQueueState` `{length, root}` from a header that
is already trusted. Then (RFC 9162 section 2.1.3.2):

1. Reject unless `queue_length == length` and `message.sequence < length`.
2. Set `fn = message.sequence`, `sn = length - 1` and
   `r = sha256(0x00 || XDR(message))`.
3. For each hash `p` of `path`, in order:
   1. Reject if `sn == 0`.
   2. If `fn` is odd or `fn == sn`, set `r = sha256(0x01 || p || r)`; then, if
      `fn` is even, shift `fn` and `sn` right together until `fn` is odd or
      `fn` is 0. Otherwise set `r = sha256(0x01 || r || p)`.
   3. Shift `fn` and `sn` right by one.
4. Accept if `sn == 0` and `r == root`; reject otherwise.

Both `length` and `root` come from the header. A path alone does not fix the
length of the tree it was made for, so neither value may be taken from the
prover.

An accepted proof shows that the contract `message.sender` inserted `payload`
and that it is entry `message.sequence` of this chain's queue. The rest is the
consumer's:

- It delivers each `sequence` at most once. The sequence is what tells apart
  two identical messages, and replaying a proof is otherwise free.
- It decides which senders it accepts. Any contract can insert.
- It interprets the payload. The chain adds no destination, height or time; a
  sender that wants them in the message writes them into the payload.

Because a later queue extends an earlier one, a consumer that has accepted
everything below some sequence under one header loses nothing by moving to a
later header.

## 6. Keeping it out of the way

Almost no contract should insert an outbound message. An event is the right
way to tell an indexer, a wallet or an application what happened, and it
costs the chain far less. The interface is arranged so that reaching the
queue is a deliberate act.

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
- The bounds are small: `kMaxOutboundMessageLen` bytes and
  `kMaxOutboundMessagesPerTransaction` messages. A sender with more to say
  inserts a hash of it and delivers the rest out of band.
- It is `experimental`, so a chain may decline to offer it.

## 7. Test vectors

Hashes and encodings are hex. `aa…` stands for that byte repeated to 32 bytes.

The empty queue has `length` 0 and `root`
`e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.

A block holds two transactions that insert messages:

- the transaction with hash `22…` inserts `"first"` and then `"second"`, both
  from the contract `aa…`;
- the transaction with hash `11…` inserts an empty message from the contract
  `bb…`.

The transaction `11…` sorts first, so the queue becomes:

| `sequence` | `sender` | `payload` | Leaf hash |
|---|---|---|---|
| 0 | `bb…` | (empty) | `71c5664a76e1dd65d5bcb38c89b4289a13731aae3671767a9bdcb4cce3cc7f60` |
| 1 | `aa…` | `6669727374` | `408ad4bffa317b56bf5bd4623c6bdfdc06e7df6d9ee85b2c7961f477d97400ca` |
| 2 | `aa…` | `7365636f6e64` | `c7eb1b4311ff25c966e86e1d5ba6d0cd76dea3da621cbbe842f980b570feb33d` |

XDR of entry 1, the input of its leaf:

```text
00000000 0000000000000001
aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
00000005 6669727374000000
```

The block's header carries `length` 3 and `root`
`680f27fccde62efa501b9cefeee8c6b674749ee2d7471db565204adc993a25ce`. The path
for entry 1 at that length is

```text
71c5664a76e1dd65d5bcb38c89b4289a13731aae3671767a9bdcb4cce3cc7f60
c7eb1b4311ff25c966e86e1d5ba6d0cd76dea3da621cbbe842f980b570feb33d
```

A later block appends entry 3, the payload `0102030405` from `bb…`, and
entry 4, `"first"` from `aa…` again. Its header carries `length` 5 and `root`
`440e954beb6951e3759ae983da073270074238d1e4ae332e0d25891d8c52aea2`. The path
for entry 1 at that length is

```text
71c5664a76e1dd65d5bcb38c89b4289a13731aae3671767a9bdcb4cce3cc7f60
2c29fbc32eabe34622ab113803c037ea587ec99b488e09ce7585630472a8c857
69382ac5e37c48625716d4e2d29e6a28b620f01554d918ac654d0f376ed5f334
```

and the path for entry 4 is the single hash

```text
eb711a9bbe43adb276d8f439a60d0e9fbe2eb74c819b55205cad4a52e13cfe5a
```
