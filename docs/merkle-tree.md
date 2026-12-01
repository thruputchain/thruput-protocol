# The binary Merkle tree

This note specifies the binary Merkle tree that commits to a list of byte
strings, and the proof that one of them is in the list. The types are in
`merkle_tree.x`.

The tree is the one RFC 6962 defines for Certificate Transparency, with
SHA-256. Nothing here depends on what the leaves are. Whatever commits to a
list with this tree says what its leaves encode, and one proof format serves
all of them.

## 1. The root

For a list of byte strings `d[0..n)`:

```text
root({})       = sha256("")
root({d})      = sha256(0x00 || d)
root(d[0..n))  = sha256(0x01 || root(d[0..k)) || root(d[k..n)))
```

where `k` is the largest power of two less than `n`. A leaf is hashed with
the prefix `0x00` and an interior node with `0x01`, so no leaf can be passed
off as an interior node or the reverse.

The root commits to the leaves and to their order. It does not by itself say
how many leaves it covers. A commitment is therefore a root together with the
number of leaves, and a verifier takes both from the same trusted place.

Appending needs little state. A list of `n` leaves splits into complete
subtrees, one for each set bit of `n`, largest first. The roots of those
subtrees are enough to append a leaf and to compute the new root, and there
are at most 64 of them. The root is those subtree roots folded from the
smallest to the largest, each step `sha256(0x01 || larger || folded)`.

## 2. Inclusion

A `MerkleInclusionProof` shows that a leaf is at position `leaf_index` in a
tree of `tree_size` leaves. It carries a `path` and neither the leaf nor the
root.

The path is the RFC 6962 audit path. For leaf `m` of `d[0..n)`:

```text
path(0, {d})      = {}
path(m, d[0..n))  = path(m, d[0..k)) : root(d[k..n))        if m < k
path(m, d[0..n))  = path(m - k, d[k..n)) : root(d[0..k))    otherwise
```

where `k` is as above and `:` appends one hash. The first hash is the leaf's
own sibling and the last is a child of the root. The path holds at most
`ceil(log2(n))` hashes.

To check a proof for the leaf bytes `d`, take a root and the number of leaves
it covers, `size`, from something already trusted. Then (RFC 9162 section
2.1.3.2):

1. Reject unless `tree_size == size` and `leaf_index < size`.
2. Set `fn = leaf_index`, `sn = size - 1` and `r = sha256(0x00 || d)`.
3. For each hash `p` of `path`, in order:
   1. Reject if `sn == 0`.
   2. If `fn` is odd or `fn == sn`, set `r = sha256(0x01 || p || r)`; then, if
      `fn` is even, shift `fn` and `sn` right together until `fn` is odd or
      `fn` is 0. Otherwise set `r = sha256(0x01 || r || p)`.
   3. Shift `fn` and `sn` right by one.
4. Accept if `sn == 0` and `r == root`; reject otherwise.

A path does not fix the size of the tree it was made for: the path for leaf 0
of three leaves also passes this check with a size of 4. So `size` and `root`
must both come from the trusted place, never from the prover, and the proof's
own `tree_size` serves only to say which commitment it was made for.

Given a trusted root and size, an accepted proof fixes the leaf's bytes and
its position. Two equal leaves at different positions have different proofs.

## 3. Test vectors

Hashes and leaves are hex. The leaves are those of the Certificate
Transparency reference tests, so the roots below can be checked against any
RFC 6962 implementation.

| Index | Leaf | `sha256(0x00 \|\| leaf)` |
|---|---|---|
| 0 | (empty) | `6e340b9cffb37a989ca544e6bb780a2c78901d3fb33738768511a30617afa01d` |
| 1 | `00` | `96a296d224f285c67bee93c30f8a309157f0daa35dc5b87e410b78630a09cfc7` |
| 2 | `10` | `0298d122906dcfc10892cb53a73992fc5b9f493ea4c9badb27b791b4127a7fe7` |
| 3 | `2021` | `07506a85fd9dd2f120eb694f86011e5bb4662e5c415a62917033d4a9624487e7` |
| 4 | `3031` | `bc1a0643b12e4d2d7c77918f44e0f4f79a838b6cf9ec5b5c283e1f4d88599e6b` |
| 5 | `40414243` | `4271a26be0d8a84f0bd54c8c302e7cb3a3b5d1fa6780a40bcce2873477dab658` |
| 6 | `5051525354555657` | `b08693ec2e721597130641e8211e7eedccb4c26413963eee6c1e2ed16ffb1a5f` |
| 7 | `606162636465666768696a6b6c6d6e6f` | `46f6ffadd3d06a09ff3c5860d2755c8b9819db7df44251788c7d8e3180de8eb1` |

The root over the first `n` leaves:

| `n` | Root |
|---|---|
| 0 | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |
| 1 | `6e340b9cffb37a989ca544e6bb780a2c78901d3fb33738768511a30617afa01d` |
| 2 | `fac54203e7cc696cf0dfcb42c92a1d9dbaf70ad9e621f4bd8d98662f00e3c125` |
| 3 | `aeb6bcfe274b70a14fb067a5e5578264db0fa9b51af5e0ba159158f329e06e77` |
| 4 | `d37ee418976dd95753c1c73862b9398fa2a2cf9b4ff0fdfe8b30cd95209614b7` |
| 5 | `4e3bbb1f7b478dcfe71fb631631519a3bca12c9aefca1612bfce4c13a86264d4` |
| 6 | `76e67dadbcdf1e10e1b74ddc608abd2f98dfb16fbce75277b5232a127f2087ef` |
| 7 | `ddb89be403809e325750d3d263cd78929c2942b7942a34b77e122c9594a74c8c` |
| 8 | `5dc9da79a70659a9ad559cb701ded9a2ab9d823aad2f4960cfe370eff4604328` |

Paths, first hash first:

`leaf_index` 0, `tree_size` 1: the empty path.

`leaf_index` 0, `tree_size` 8:

```text
96a296d224f285c67bee93c30f8a309157f0daa35dc5b87e410b78630a09cfc7
5f083f0a1a33ca076a95279832580db3e0ef4584bdff1f54c8a360f50de3031e
6b47aaf29ee3c2af9af889bc1fb9254dabd31177f16232dd6aab035ca39bf6e4
```

`leaf_index` 5, `tree_size` 8:

```text
bc1a0643b12e4d2d7c77918f44e0f4f79a838b6cf9ec5b5c283e1f4d88599e6b
ca854ea128ed050b41b35ffc1b87b8eb2bde461e9e3b5596ece6b9d5975a0ae0
d37ee418976dd95753c1c73862b9398fa2a2cf9b4ff0fdfe8b30cd95209614b7
```

`leaf_index` 2, `tree_size` 3:

```text
fac54203e7cc696cf0dfcb42c92a1d9dbaf70ad9e621f4bd8d98662f00e3c125
```

`leaf_index` 1, `tree_size` 5:

```text
6e340b9cffb37a989ca544e6bb780a2c78901d3fb33738768511a30617afa01d
5f083f0a1a33ca076a95279832580db3e0ef4584bdff1f54c8a360f50de3031e
bc1a0643b12e4d2d7c77918f44e0f4f79a838b6cf9ec5b5c283e1f4d88599e6b
```

`leaf_index` 4, `tree_size` 5: a leaf with no sibling at its own level, so the
path is one hash, the root over the first four leaves.

```text
d37ee418976dd95753c1c73862b9398fa2a2cf9b4ff0fdfe8b30cd95209614b7
```

`leaf_index` 6, `tree_size` 7:

```text
0ebc5d3437fbe2db158b9f126a1d118e308181031d0a949f8dededebc558ef6a
d37ee418976dd95753c1c73862b9398fa2a2cf9b4ff0fdfe8b30cd95209614b7
```

Seven leaves split into complete subtrees of 4, 2 and 1 leaves, with roots

```text
d37ee418976dd95753c1c73862b9398fa2a2cf9b4ff0fdfe8b30cd95209614b7
0ebc5d3437fbe2db158b9f126a1d118e308181031d0a949f8dededebc558ef6a
b08693ec2e721597130641e8211e7eedccb4c26413963eee6c1e2ed16ffb1a5f
```

which fold to the root for `n` = 7 above.
