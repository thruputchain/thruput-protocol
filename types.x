namespace hogd {

/// Encodes a 128-bit unsigned integer as two 64-bit unsigned integers.
/// Under the standard XDR encoding, this type serializes as a big-endian u128.
struct uint128_xdr {
  unsigned hyper highbits;
  unsigned hyper lowbits;
};

/// Encodes a 128-bit signed integer as two 64-bit signed integers.
/// Under the standard XDR encoding, this type serializes as a big-endian i128.
struct int128_xdr {
  hyper highbits;
  unsigned hyper lowbits;
};

/// Network protocol version.
typedef unsigned int Protocol; // #[rust(newtype)]

/// uint64_t, Unix time as nanoseconds elapsed since
/// January 1, 1970 UTC
// The Rust bindings keep the integer private, so that code states the unit
// of any number it converts to or from one of these.
typedef unsigned hyper TimePoint; // #[rust(newtype)] #[rust(no_debug)] #[rust(private_inner)]

/// uint64_t, a length of time in nanoseconds: the difference between
/// two TimePoints, in the unit of TimePoint.
typedef unsigned hyper TimeSpan; // #[rust(newtype)] #[rust(no_debug)] #[rust(private_inner)]

/// Typedef representing a length of memory in bytes, within
/// a contract's memory.  This is primarily used as an argument to syscalls,
/// and should not be directly used by most contracts.
typedef unsigned int RuntimeMemoryLength; // uint32_t

// TODO: consider using a smaller type for GasAmount
/// Represents a quantity of gas.  Alias of u64.
typedef unsigned hyper GasAmount; // uint64_t

/// Represents a 512-bit Ed25519 signature.
typedef opaque Ed25519Signature[64]; // #[rust(newtype)]
/// Canonical compressed Ristretto255 group element.
typedef opaque Ristretto255Point[32]; // #[rust(newtype)]
/// An unsigned 256-bit integer as a syscall passes it: 32 bytes, least
/// significant byte first.
typedef opaque U256Le[32]; // #[rust(newtype)]

/// Represents a 256-bit Ed25519 public key.
typedef opaque Ed25519PublicKey[32]; // #[rust(newtype)]
/// Represents a 64-byte Ed25519 secret key.
typedef opaque Ed25519SecretKey[64]; // #[rust(newtype)] #[rust(no_debug)]

/// Represents an ML-DSA-65 (FIPS 204) signature.
///
/// Not every byte string of this length is a well-formed signature;
/// verification rejects malformed ones like any other invalid signature.
typedef opaque MlDsa65Signature[3309]; // #[rust(newtype)]
/// Represents an ML-DSA-65 (FIPS 204) public key.
typedef opaque MlDsa65PublicKey[1952]; // #[rust(newtype)]
/// Represents a 4032-byte ML-DSA-65 (FIPS 204) secret key.
typedef opaque MlDsa65SecretKey[4032]; // #[rust(newtype)] #[rust(no_debug)]

/// Represents the cryptographic scheme used for a signature or public key.
enum CryptographicScheme {
  Ed25519 = 0,

  /// ML-DSA-65 (FIPS 204), pure ML-DSA (not HashML-DSA) with an empty
  /// context string.
  MlDsa65 = 1
};

/// Union of a Signature type over the various cryptographic schemes.
///
/// The ML-DSA arms of Signature, PublicKey and SecretKey are boxed (heap
/// allocated) in both C++ and Rust, so that Ed25519 signatures and keys, which
/// are most of them, do not each take the size of the largest ML-DSA value in
/// memory.
union Signature switch (CryptographicScheme scheme)
{
case Ed25519:
  Ed25519Signature ed25519;
case MlDsa65:
  MlDsa65Signature mldsa65; // #[rust(box_ptr)], #[cpp(box)]
};

/// Union of a PublicKey type over the various cryptographic schemes.
union PublicKey switch (CryptographicScheme scheme)
{
case Ed25519:
  Ed25519PublicKey ed25519;
case MlDsa65:
  MlDsa65PublicKey mldsa65; // #[rust(box_ptr)], #[cpp(box)]
};

/// SHA-256 hash committing to a [`PublicKey`], scheme included:
/// `sha256(cxs(DomainSeparator("PublicKey")) || cxs(PublicKey))`.
///
/// A fixed-size stand-in for public keys of any scheme, so that types
/// exposed to contracts do not grow with the largest key.
typedef opaque PublicKeyHash[32]; // #[rust(newtype)]

/// Union of a SecretKey type over the various cryptographic schemes.
union SecretKey switch (CryptographicScheme scheme)
{
case Ed25519:
  Ed25519SecretKey ed25519;
case MlDsa65:
  MlDsa65SecretKey mldsa65; // #[rust(box_ptr)], #[cpp(box)]
};

/// An ExtensionPoint is a struct that can be embedded as the first
/// element of other XDR structs in order to allow future upgradeability
/// without breaking serialization of pre-existing objects.
/// This serializes as a 32-bit integer.  In its current state,
/// the only valid byte value is 0, but a struct that embeds this can
/// later replace itself with a union (with the prior struct as variant 0)
/// without breaking backwards compatibility.
// #[rust(ConstWriteXDR)]
union ExtensionPoint switch (int v)
{
case 0:
  void;
};

/// Represents a 256-bit SHA-256 hash.
typedef opaque SHA256Hash[32]; // #[rust(newtype)] #[rust(no_debug)]

/// SHA-256 of the XDR-encoded `ConsensusValue`; the canonical block identity.
typedef SHA256Hash ConsensusValueHash; // #[rust(newtype)]

typedef SHA256Hash NetworkHash; // #[rust(newtype)]

/// SHA-256 of the XDR-encoded ConfigHashPreimage.
typedef SHA256Hash ConfigHash; // #[rust(newtype)]

/// Hash of the Thruput database contents.
/// Format is a 2048-byte LtHash16 hash.
typedef opaque StorageLongHash[2048]; // #[rust(newtype)]

typedef SHA256Hash StorageShortHash; // #[rust(newtype)]

typedef SHA256Hash TxsHash; // #[rust(newtype)]

/// Commits to the set of a block's executed transactions, with their events.
///
/// It is the SHA-256 of a 2048-byte LtHash16 state: 1024 little-endian 16-bit
/// integers, which start at zero. Each transaction adds, to each integer modulo
/// 2^16, its counterpart in the first 2048 bytes of the BLAKE3 output for
///
/// ```text
/// XDR(TxEventLog) || XDR(NondeterministicProposalData)
/// ```
///
/// The hash does not depend on the order of the transactions, and has no proof
/// that one transaction is among them.
typedef SHA256Hash EventsHash; // #[rust(newtype)]

/// Hash of proposal header
typedef SHA256Hash ProposalHeaderHash; // #[rust(newtype)]

/// Represents a 256-bit contract address.
/// In the Thruput storage model, each contract is deployed at a
/// 32-byte unique `ContractAddress`.
typedef opaque ContractAddress[32]; // #[rust(newtype)] #[rust(no_debug)]

/// Each ContractAddress owns a namespace of storage keys.
///
/// Most of the keyspace is made up of ContractData keys, which are indexed
/// by 32-byte (arbitrary) identifiers (the `StorageKeyContractData` type).
/// The other variants here have special purposes, and cannot be freely accessed
/// by contracts.
///
/// Contracts are free to set their own conventions for indexing data within
/// the StorageKeyContractData subspace.
enum StorageKeyType {
  /// Contract-controlled data.
  ///
  /// Stores arbitrary data managed by the contract at this address.
  ContractData = 0,

  /// Native token balance.
  ///
  /// Stores the free balance of the native token for this address.
  FreeNativeTokenBalance = 1,

  /// Address authorization data.
  ///
  /// Stores [`AddressAuthData`] - the authorization configuration: public
  /// keys, their weights, and the required weight.
  AuthData = 2,

  /// Address metadata.
  ///
  /// Stores [`DeployedContractHash`] - metadata about the contract deployed
  /// at this address (hash, size, type).
  Metadata = 3,

  /// Replay cache for nonce tracking.
  ///
  /// Stores a set of active [`Uniquifier`] objects
  /// to prevent transaction replay attacks.
  ReplayCache = 4,

  /// The address's outbound queue (see [`OutboundHash`]).
  ///
  /// Not storage: no item is ever stored here, and nothing can be read from
  /// it. The key exists so that an insert into the queue is a
  /// [`StorageDelta`], held and rolled back with the transaction's others.
  OutboundQueue = 5
};

/// Represents an arbitrary 32-byte key into contract storage.
/// This is the key type that contracts directly manipulate
typedef opaque StorageKeyContractData[32]; // #[rust(newtype)]

/// Union of a StorageKey type over the various storage key types.
union StorageKey switch (StorageKeyType key_type)
{
case ContractData:
  StorageKeyContractData contract_data_key;
case FreeNativeTokenBalance:
  void;
case AuthData:
  void;
case Metadata:
  void;
case ReplayCache:
  void;
case OutboundQueue:
  void;
  // TODO: add other key types
};

const kNativeTokenDivisibility = 10'000'000; // #[rust(const=u32)]
// Each native token is divisible into 10^7 base units

/// In the global storage, every item is indexed by a unique [contract address + storage key] pair.
struct AddressAndKey {
  ContractAddress address;
  StorageKey key;
};

/// BlockHeight is the height of a block, measured as the number of blocks since the genesis of the chain.
/// The first block of transactions is at height 0.
/// It is signed to prevent overflows in
/// calculations.
typedef hyper BlockHeight; // #[rust(newtype)] #[rust(private_inner)]

} // namespace hogd
