namespace hogd {
union Claim switch (SpecKind kind) {
case kSpecKindA:
  struct {
    opaque key[32];
    int weight;
  } keyed;
case kSpecKindB:
  void;
};
struct Transaction {
  SpecItem root;
  Claim claim;
  unsigned hyper nonce;
};
}
