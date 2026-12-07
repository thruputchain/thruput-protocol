namespace hogd {
const kMaxName = 0x10;
typedef string SpecString<kMaxName>;
enum SpecKind { kSpecKindA = 0, kSpecKindB = 1 };
struct SpecItem {
  SpecString name;
  SpecKind kind;
  SpecItem *next;
};
}
