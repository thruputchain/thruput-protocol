namespace hogd {
enum Rv32ArtifactExtensionKind { kRv32ExtensionContractSpec = 1 };
struct Rv32ArtifactExtension {
  unsigned int kind;
  opaque body<>;
};
typedef Rv32ArtifactExtension Rv32ArtifactExtensions<>;
struct Rv32ContractSpecExtension {
  unsigned int schema_version;
  opaque spec<>;
};
}
