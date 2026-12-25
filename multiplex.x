namespace hogd {

enum MultiplexMessageType {
  MultiplexMessageInvalid = 0,
  MultiplexMessageSubmittedTxs = 1,
  MultiplexMessageConsensusBasis = 2,
  MultiplexMessageEnvelope = 3,
};

// A basis that a validator disseminates.
// #[rust(untrusted)] #[rust(no_clone)]
struct DisseminatedBasis {
  ConsensusBasis basis;
};

// #[rust(no_clone)]
union MultiplexMessage switch (MultiplexMessageType type)
{
case MultiplexMessageSubmittedTxs:
  SubmittedTransactions submitted;
case MultiplexMessageConsensusBasis:
  DisseminatedBasis basis; // #[rust(untrusted)]
case MultiplexMessageEnvelope:
  BristleconeEnvelope envelope; // #[rust(untrusted)]
default:
  void;
};

} // namespace hogd
