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
typedef opaque NetworkHash[32];
union PublicKey switch (int scheme) {
case 0:
  opaque ed25519[32];
};
struct DomainSeparator {
  int ext;
  opaque domain_separator<256>;
};
struct ContractDeploymentHashPreimage {
  opaque deployer[32];
  opaque contract_hash[32];
};
struct Transaction {
  SpecItem root;
  Claim claim;
  unsigned hyper nonce;
};
}
