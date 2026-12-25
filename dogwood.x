namespace hogd {

// trees

// The most nodes a route tree has.
const kDogwoodMaxRouteNodes = 1000; // #[rust(const=u32)]

// A node of a route tree: a validator, and how many children it has there.
struct DogwoodTreeNode {
  ValidatorID node;
  DogwoodInt32 num_children;
};

// A route tree, as its nodes in pre-order: the root, then the subtree of
// each of its children in turn, each laid out the same way. The counts give
// the shape: the tree whose root A has the children B and C, where B has the
// child D, is [(A, 2), (B, 1), (D, 0), (C, 0)]. A list is a tree only if the
// root's subtree, read this way, ends exactly at the end of the list. A
// route's validators are distinct, and its root is the source of the
// delivery that carries or names it.
typedef DogwoodTreeNode DogwoodTree<kDogwoodMaxRouteNodes>;

// The SHA-256 hash of a DogwoodTree's XDR encoding (the length, then the
// nodes).
typedef SHA256Hash DogwoodTreeHash;

// protocol

typedef DogwoodInt64 DogwoodTransmissionID;

enum DogwoodTransmissionType {
  DogwoodTransmissionPayload = 0,
  DogwoodTransmissionRoute = 1,
};

// A delivery's route, by what its transmission carries. A payload travels
// along a tree its source disseminated earlier in a DogwoodRouting, named by
// hash; a DogwoodRouting carries its own tree.
union DogwoodRoute switch (DogwoodTransmissionType type)
{
case DogwoodTransmissionPayload:
  DogwoodTreeHash route_hash;
case DogwoodTransmissionRoute:
  DogwoodTree route_tree;
};

// The largest payload a transmission carries.
const kDogwoodMaxPayloadBytes = 1000000000; // #[rust(const=u32)]

// The largest chunk: the largest maximum in the regime table below.
const kDogwoodMaxChunkBytes = 500000; // #[rust(const=u32)]

// A transmission of num_payload_bytes bytes, at least 1 and at most
// kDogwoodMaxPayloadBytes, from a delivery's source, which numbers its own
// transmissions, coded under the regime its other fields state. A receiver
// requires the regime the table below gives for num_payload_bytes, so that a
// sender and a receiver on different regimes find out at the first chunk:
//
//   num_payload_bytes   payload sheaves   parity sheaves   max chunk bytes
//   < 100,000           1                 2                34,000
//   < 1,000,000         5                 2                100,000
//   < 10,000,000        5                 2                250,000
//   otherwise           5                 2                500,000
//
// Each payload sheaf holds the next ceil(num_payload_bytes /
// num_payload_sheaves) bytes of the payload (the last sheaves may hold
// fewer, or none), cut into ceil(that / max_bytes_per_chunk) chunks of equal
// size; a chunk the payload does not fill is padded with zeros. Reed-Solomon
// coding across the sheaves gives the parity sheaves, which follow the
// payload sheaves in sheaf_index. Every chunk of a transmission has the same
// size.
struct DogwoodTransmission {
  DogwoodTransmissionID transmission_id;
  DogwoodInt64 num_payload_bytes;
  DogwoodInt32 num_payload_sheaves;
  DogwoodInt32 num_parity_sheaves;
  DogwoodInt32 max_bytes_per_chunk;
  DogwoodInt32 shuffle_seed; // used to shuffle sheafs for cross-sheaf coding
};

struct DogwoodChunk {
  DogwoodInt32 sheaf_index;
  DogwoodInt32 chunk_index;
  opaque chunk<kDogwoodMaxChunkBytes>;
};

struct DogwoodPackage {
  DogwoodTransmission transmission;
  DogwoodChunk chunk;
};

// messages

// A chunk of one of source_id's transmissions, on its way along route.
struct DogwoodDelivery {
  ValidatorID source_id;
  DogwoodRoute route;
  DogwoodPackage pkg;
};

// The most routes a routing message carries.
const kDogwoodMaxRoutes = 32; // #[rust(const=u32)]

// The routes its source disseminates, each rooted at that source, in no
// particular order.
// #[rust(untrusted)]
struct DogwoodRouting {
  DogwoodTree routes<kDogwoodMaxRoutes>;
};

// signed messages

// A delivery, signed by its source. A receiver checks that the source is in
// its relevant set and that the signature verifies before it does anything
// else with the delivery.
// #[rust(untrusted)]
struct DogwoodDeliveryEnvelope {
  Signature signature;
  DogwoodDelivery delivery;
};

program Dogwood
{
  version Dogwood1
  {

    void dogwood_null(void) = 0;

    void dogwood_deliver(DogwoodDeliveryEnvelope) = 10;
  }
  = 1;
}
= 0x8ee82002;

} // namespace hogd
