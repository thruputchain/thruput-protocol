namespace hogd {

// trees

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
// route's validators are distinct.
typedef DogwoodTreeNode DogwoodTree<>;

// The SHA-256 hash of a DogwoodTree's XDR encoding (the length, then the
// nodes).
typedef SHA256Hash DogwoodTreeHash;

// protocol

typedef DogwoodInt64 DogwoodStreamID;
typedef DogwoodInt64 DogwoodTransmissionID;

struct DogwoodStream {
  ValidatorID source_id;
  DogwoodStreamID stream_id;
};

// A delivery's route: the hash of a tree its sender disseminated earlier in a
// DogwoodRouting, or the tree itself.
struct DogwoodRoute {
  DogwoodTreeHash *route_hash;
  DogwoodTree *route_tree;
};

enum DogwoodTransmissionType {
  DogwoodTransmissionPayload = 0,
  DogwoodTransmissionRoute = 1,
};

struct DogwoodTransmission {
  DogwoodTransmissionID transmission_id;
  DogwoodTransmissionType type;
  DogwoodInt64 num_payload_bytes;
  DogwoodInt32 num_payload_sheaves;
  DogwoodInt32 num_parity_sheaves;
  DogwoodInt32 max_bytes_per_chunk;
  DogwoodInt32 shuffle_seed; // used to shuffle sheafs for cross-sheaf coding
};

struct DogwoodChunk {
  DogwoodInt32 sheaf_index;
  DogwoodInt32 chunk_index;
  opaque chunk<>;
};

struct DogwoodPackage {
  DogwoodTransmission transmission;
  DogwoodChunk chunk;
};

// messages

struct DogwoodDelivery {
  DogwoodStream stream;
  DogwoodRoute route;
  DogwoodPackage pkg;
};

struct DogwoodRouting {
  DogwoodTree routes<>;
};

// signed messages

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
