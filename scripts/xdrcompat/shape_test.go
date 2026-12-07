package main

import (
	"strconv"
	"strings"
	"testing"
)

func procOf(t *testing.T, m *Model, ret string) Proc {
	t.Helper()
	return Proc{Name: "P", Ret: TypeSpec{Base: ret}}
}

func TestShapeIgnoresNames(t *testing.T) {
	a := model(t, map[string]string{"a.x": "struct B { hyper z; }; struct A { int x; B y; };"})
	b := model(t, map[string]string{"a.x": "struct R { hyper s; }; struct Q { int p; R q; };"})
	_, ra := a.procShape(procOf(t, a, "A"), "")
	_, rb := b.procShape(procOf(t, b, "Q"), "")
	if ra != rb {
		t.Fatalf("names leaked into shape:\n%s\n%s", ra, rb)
	}
}

func TestShapeResolvesConstantSpelling(t *testing.T) {
	a := model(t, map[string]string{"a.x": "const N = 0x10; struct S { opaque a[N]; };"})
	b := model(t, map[string]string{"a.x": "struct S { opaque a[16]; };"})
	if x, y := a.declShape("S"), b.declShape("S"); x != y {
		t.Fatalf("%s != %s", x, y)
	}
}

func TestShapeIncludesEnumValues(t *testing.T) {
	a := model(t, map[string]string{"a.x": "enum E { A = 0, B = 1 };"})
	b := model(t, map[string]string{"a.x": "enum E { A = 0, B = 1, C = 5 };"})
	if a.declShape("E") == b.declShape("E") {
		t.Fatal("added enum case did not change digest shape")
	}
	if got := b.declShape("E"); got != "enum(0,1,5)" {
		t.Fatalf("got %s", got)
	}
	if a.wireDecl("E", map[string]bool{}) != b.wireDecl("E", map[string]bool{}) {
		t.Fatal("compat shape changed")
	}
}

func TestShapeAcrossFiles(t *testing.T) {
	one := model(t, map[string]string{"a.x": "struct B { hyper z; }; struct A { int x; B y; };"})
	two := model(t, map[string]string{"a.x": "struct A { int x; B y; };", "b.x": "struct B { hyper z; };"})
	if x, y := one.declShape("A"), two.declShape("A"); x != y {
		t.Fatalf("%s != %s", x, y)
	}
}

func TestShapeRecursiveTerminates(t *testing.T) {
	m := model(t, map[string]string{"a.x": "struct L { int v; L *next; };"})
	a, b := m.declShape("L"), m.declShape("L")
	if a == "" || a != b {
		t.Fatalf("unstable: %q %q", a, b)
	}
	r := model(t, map[string]string{"a.x": "struct M { int v; M *next; };"})
	if a != r.declShape("M") {
		t.Fatal("recursive shape leaks type name")
	}
}

func TestShapeFieldAdditionChanges(t *testing.T) {
	a := model(t, map[string]string{"a.x": "struct S { int x; };"})
	b := model(t, map[string]string{"a.x": "struct S { int x; int y; };"})
	if a.declShape("S") == b.declShape("S") {
		t.Fatal("field addition did not change shape")
	}
}

func TestShapeUnion(t *testing.T) {
	src := "enum K { A = 0, B = 0x2 }; union U switch (K k) { case A: int a; case B: hyper b; default: void; };"
	a := model(t, map[string]string{"a.x": src})
	got := a.declShape("U")
	want := "union(enum(0,2);0=>int,2=>hyper,default=>void)"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Renames of the union, the enum and its cases leave the shape alone.
	b := model(t, map[string]string{"a.x": "enum Q { X = 0, Y = 2 }; union V switch (Q q) { case X: int p; case Y: hyper r; default: void; };"})
	if got != b.declShape("V") {
		t.Fatalf("names leaked: %s", b.declShape("V"))
	}
	// The discriminant type is part of the shape.
	c := model(t, map[string]string{"a.x": "union U switch (unsigned int k) { case 0: int a; case 2: hyper b; default: void; };"})
	if got == c.declShape("U") {
		t.Fatal("discriminant type did not change shape")
	}
	// A different arm value changes the shape.
	d := model(t, map[string]string{"a.x": strings.Replace(src, "hyper b", "int b", 1)})
	if got == d.declShape("U") {
		t.Fatal("arm value did not change shape")
	}
	// A label moving to another enum value changes the shape.
	e := model(t, map[string]string{"a.x": strings.Replace(src, "B = 0x2", "B = 3", 1)})
	if got == e.declShape("U") {
		t.Fatal("label value did not change shape")
	}
}

func TestShapeUnionLabelSpelling(t *testing.T) {
	a := model(t, map[string]string{"a.x": "union U switch (int k) { case 0x1: int a; case 2: hyper b; };"})
	b := model(t, map[string]string{"a.x": "const ONE = 1; union U switch (int k) { case ONE: int a; case 0x2: hyper b; };"})
	if x, y := a.declShape("U"), b.declShape("U"); x != y {
		t.Fatalf("%s != %s", x, y)
	}
	if want := "union(int;1=>int,2=>hyper)"; a.declShape("U") != want {
		t.Fatalf("got %s want %s", a.declShape("U"), want)
	}
}

func TestShapeInlineTypes(t *testing.T) {
	a := model(t, map[string]string{"a.x": "struct W { int w; }; struct S { union switch (int v) { case 0: struct { W w; hyper h; } v0; } body; };"})
	b := model(t, map[string]string{"a.x": "struct Z { int z; }; struct T { union switch (int q) { case 0: struct { Z z; hyper g; } r; } c; };"})
	x, y := a.declShape("S"), b.declShape("T")
	if x != y {
		t.Fatalf("%s != %s", x, y)
	}
	if want := "struct(union(int;0=>struct(struct(int),hyper)))"; x != want {
		t.Fatalf("got %s want %s", x, want)
	}
	c := model(t, map[string]string{"a.x": "struct W { int w; }; struct S { union switch (int v) { case 0: struct { W w; int h; } v0; } body; };"})
	if x == c.declShape("S") {
		t.Fatal("inline field type did not change shape")
	}
}

func TestProcShapeWithArguments(t *testing.T) {
	a := model(t, map[string]string{"a.x": "struct Req { int x; }; struct Rsp { hyper y; }; program P { version V { Rsp call(Req, unsigned int, opaque<16>) = 1; } = 1; } = 0x20000001;"})
	p := a.Programs["P"].Versions[1].Procs[1]
	args, ret, err := a.procShapeChecked(p, "")
	if err != nil {
		t.Fatal(err)
	}
	if args != "struct(int),unsigned int,var<16>(opaque)" || ret != "struct(hyper)" {
		t.Fatalf("args=%q ret=%q", args, ret)
	}
	b := model(t, map[string]string{"a.x": "struct Req { int x; }; struct Rsp { hyper y; }; program P { version V { Rsp call(unsigned int, Req, opaque<16>) = 1; } = 1; } = 0x20000001;"})
	args2, _, err := b.procShapeChecked(b.Programs["P"].Versions[1].Procs[1], "")
	if err != nil || args2 == args {
		t.Fatalf("argument order must matter: %q %v", args2, err)
	}
}

func TestDigestShapeRejectsUnresolvable(t *testing.T) {
	for name, src := range map[string]string{
		"unresolved base":     "struct S { Missing m; };",
		"non-integer bound":   "struct S { opaque a[UNKNOWN]; };",
		"non-integer enum":    "enum S { A = FOO, B = 2 };",
		"valueless enum case": "enum S { A, B = 2 };",
		"unknown label":       "enum K { A = 0 }; union S switch (K k) { case Nope: int a; };",
		"non-integer label":   "union S switch (int k) { case Nope: int a; };",
		"unresolved in union": "union S switch (int k) { case 0: Missing a; };",
		"unresolved inline":   "struct S { struct { Missing m; } i; };",
	} {
		t.Run(name, func(t *testing.T) {
			m := model(t, map[string]string{"a.x": src})
			shape, err := m.declShapeChecked("S")
			if err == nil {
				t.Fatalf("expected an error, got shape %q", shape)
			}
			// The compat view stays lenient.
			_ = m.wireDecl("S", map[string]bool{})
		})
	}
}

func TestShapeBoolDiscriminant(t *testing.T) {
	m := model(t, map[string]string{"a.x": "union U switch (bool b) { case TRUE: int x; case FALSE: void; };"})
	got, err := m.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	if want := "union(bool;0=>void,1=>int)"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestBoolUnionLiteralsTakePrecedence(t *testing.T) {
	for _, labels := range []string{"case TRUE: int x; case FALSE: void;", "case YES: int x; case NO: void;"} {
		m := model(t, map[string]string{
			"other.x": "namespace other { const TRUE = 0; const FALSE = 1; }",
			"wire.x":  "const YES = TRUE; const NO = FALSE; union U switch (bool b) { " + labels + " };",
		})
		if got, err := m.declShapeChecked("U"); err != nil || got != "union(bool;0=>void,1=>int)" {
			t.Errorf("%s: got %q, err %v", labels, got, err)
		}
	}
}

func TestShapeTypedefEnumDiscriminant(t *testing.T) {
	m := model(t, map[string]string{"a.x": "enum K { A = 3, B = 7 }; typedef K KAlias; union U switch (KAlias k) { case A: int x; case B: void; };"})
	got, err := m.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	if want := "union(enum(3,7);3=>int,7=>void)"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

// A typedef frame emits no shape node, so it must not count towards the depth
// of a recursive reference. Without that, B.next pointing at A and B.next
// pointing (through a typedef) at B both render as optional(recursive#1).
func TestShapeRecursiveDepthCountsStructuralFrames(t *testing.T) {
	toA := model(t, map[string]string{"a.x": "struct A { int x; B b; }; struct B { A *next; };"})
	toB := model(t, map[string]string{"a.x": "struct A { int x; B b; }; typedef B *BPtr; struct B { BPtr next; };"})
	x, err := toA.declShapeChecked("A")
	if err != nil {
		t.Fatal(err)
	}
	y, err := toB.declShapeChecked("A")
	if err != nil {
		t.Fatal(err)
	}
	if x == y {
		t.Fatalf("pointer to A and pointer to B hash alike: %s", x)
	}
	if want := "struct(int,struct(optional(recursive#1)))"; x != want {
		t.Fatalf("got %s want %s", x, want)
	}
	if want := "struct(int,struct(optional(recursive#0)))"; y != want {
		t.Fatalf("got %s want %s", y, want)
	}
}

func TestShapeRecursiveStableUnderTypedefRename(t *testing.T) {
	plain := model(t, map[string]string{"a.x": "struct L { int v; L *next; };"})
	aliased := model(t, map[string]string{"a.x": "struct L { int v; Link *next; }; typedef L Link; typedef Link List;"})
	x, err := plain.declShapeChecked("L")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"L", "Link", "List"} {
		y, err := aliased.declShapeChecked(k)
		if err != nil {
			t.Fatal(err)
		}
		if x != y {
			t.Fatalf("%s: %s != %s", k, y, x)
		}
	}
}

func TestShapeRejectsTypedefOnlyCycle(t *testing.T) {
	m := model(t, map[string]string{"a.x": "typedef T2 *T1; typedef T1 *T2;"})
	if s, err := m.declShapeChecked("T1"); err == nil {
		t.Fatalf("expected an error, got %s", s)
	}
}

func TestShapeUnionLabelsIndependentOfGrouping(t *testing.T) {
	grouped := model(t, map[string]string{"a.x": "enum K { A = 0, B = 1, C = 2 }; union U switch (K k) { case A: case B: void; case C: int c; };"})
	split := model(t, map[string]string{"a.x": "enum K { A = 0, B = 1, C = 2 }; union U switch (K k) { case B: void; case C: int c; case A: void; };"})
	x, err := grouped.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	y, err := split.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	if x != y {
		t.Fatalf("%s != %s", x, y)
	}
	if want := "union(enum(0,1,2);0=>void,1=>void,2=>int)"; x != want {
		t.Fatalf("got %s want %s", x, want)
	}
	// Moving a label to another arm still changes the shape.
	moved := model(t, map[string]string{"a.x": "enum K { A = 0, B = 1, C = 2 }; union U switch (K k) { case A: void; case B: case C: int c; };"})
	if z, _ := moved.declShapeChecked("U"); z == x {
		t.Fatal("moving a label between arms did not change the shape")
	}
}

func TestShapeUnionLabelsSortNumerically(t *testing.T) {
	m := model(t, map[string]string{"a.x": "union U switch (int k) { case 10: int a; case 2: hyper b; case -1: void; default: void; };"})
	got, err := m.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	if want := "union(int;-1=>void,2=>hyper,10=>int,default=>void)"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestShapeRejectsDuplicateUnionLabel(t *testing.T) {
	m := model(t, map[string]string{"a.x": "const ONE = 1; union U switch (int k) { case 1: int a; case ONE: hyper b; };"})
	if s, err := m.declShapeChecked("U"); err == nil {
		t.Fatalf("expected an error, got %s", s)
	}
}

func TestShapeDigitSeparators(t *testing.T) {
	a := model(t, map[string]string{"a.x": "const kMax = 2'000'000; struct S { opaque a<kMax>; };"})
	b := model(t, map[string]string{"a.x": "struct S { opaque a<2000000>; };"})
	x, err := a.declShapeChecked("S")
	if err != nil {
		t.Fatal(err)
	}
	if y := b.declShape("S"); x != y {
		t.Fatalf("%s != %s", x, y)
	}
}

func TestShapeTypedefBoolDiscriminant(t *testing.T) {
	direct := model(t, map[string]string{"a.x": "union U switch (bool b) { case TRUE: int x; case FALSE: void; };"})
	aliased := model(t, map[string]string{"a.x": "typedef bool Flag; typedef Flag Flag2; union U switch (Flag2 b) { case TRUE: int x; case FALSE: void; };"})
	x, err := direct.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	y, err := aliased.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	if x != y {
		t.Fatalf("%s != %s", x, y)
	}
}

// contract.x and contract_spec.x both declare hogd.ContractType: an enum in
// one, a recursive union in the other. Each file's references resolve to its
// own declaration; a reference from any other file is ambiguous.
const sameNameEnumFile = "namespace hogd { enum CT { kA = 0, kB = 1 }; union C switch (CT t) { case kA: int x; case kB: void; }; }"
const sameNameUnionFile = "namespace hogd { enum CTK { kS = 0, kV = 1 }; union CT switch (CTK v) { case kS: void; case kV: CT inner<>; }; }"

// artifactWrapperFile declares the artifact wrapper types the contract-spec
// digest requires.
const artifactWrapperFile = "namespace hogd { const kRv32ContractSpecSchemaVersion = 2; enum Rv32ArtifactExtensionKind { kRv32ExtensionContractSpec = 1 }; struct Rv32ArtifactExtension { unsigned int kind; opaque body<>; }; typedef Rv32ArtifactExtension Rv32ArtifactExtensions<>; struct Rv32ContractSpecExtension { unsigned int v; opaque spec<>; }; }"

func TestShapeResolvesSameNamedDeclarationsInDeclaringFile(t *testing.T) {
	m := model(t, map[string]string{"contract.x": sameNameEnumFile, "contract_spec.x": sameNameUnionFile, "wrapper.x": artifactWrapperFile})
	spec, err := contractSpecDigest(m)
	if err != nil {
		t.Fatal(err)
	}
	changed := model(t, map[string]string{"contract.x": sameNameEnumFile, "contract_spec.x": strings.Replace(sameNameUnionFile, "case kS: void;", "case kS: int s;", 1), "wrapper.x": artifactWrapperFile})
	spec2, err := contractSpecDigest(changed)
	if err != nil {
		t.Fatal(err)
	}
	if spec == spec2 {
		t.Fatal("giving the contract-spec union's void arm a payload left contractSpec unchanged")
	}
	got, err := m.declShapeChecked("hogd.C")
	if err != nil {
		t.Fatal(err)
	}
	if want := "union(enum(0,1);0=>int,1=>void)"; got != want {
		t.Fatalf("contract.x's union must switch on its own enum: got %s want %s", got, want)
	}
	if s, err := m.declShapeChecked("hogd.CT"); err == nil {
		t.Fatalf("hogd.CT names two declarations; expected an error, got %s", s)
	}
	third := model(t, map[string]string{"contract.x": sameNameEnumFile, "contract_spec.x": sameNameUnionFile, "other.x": "namespace hogd { struct S { CT c; }; }"})
	if s, err := third.declShapeChecked("hogd.S"); err == nil {
		t.Fatalf("a reference from a third file is ambiguous; expected an error, got %s", s)
	}
}

// An unrelated constant in another namespace must not capture a label that
// is a case of the discriminant enum.
func TestShapeUnionLabelPrefersDiscriminantEnum(t *testing.T) {
	src := "namespace b { enum R { Ok = 0, Bad = 1 }; union U switch (R r) { case Ok: int x; case Bad: void; }; program P { version V { U get(void) = 1; } = 1; } = 0x20000002; }"
	plain := model(t, map[string]string{"b.x": src})
	extra := model(t, map[string]string{"a.x": "namespace a { const Ok = 7; }", "b.x": src})
	var shapes []string
	for _, m := range []*Model{plain, extra} {
		p := m.Programs["b.P"].Versions[1].Procs[1]
		_, ret, err := m.procShapeChecked(p, "b")
		if err != nil {
			t.Fatal(err)
		}
		shapes = append(shapes, ret)
	}
	if shapes[0] != shapes[1] {
		t.Fatalf("an unrelated namespaced constant changed a procedure shape: %s != %s", shapes[1], shapes[0])
	}
	if want := "union(enum(0,1);0=>int,1=>void)"; shapes[0] != want {
		t.Fatalf("got %s want %s", shapes[0], want)
	}
}

// The anonymous body of a typedef is a struct node with an identity of its
// own, so recursion through it terminates like a named recursive struct.
func TestShapeRecursiveThroughAnonymousTypedefBody(t *testing.T) {
	named := model(t, map[string]string{"a.x": "struct T { int v; T *next; };"})
	anon := model(t, map[string]string{"a.x": "typedef struct { int v; T *next; } T;"})
	x, err := named.declShapeChecked("T")
	if err != nil {
		t.Fatal(err)
	}
	y, err := anon.declShapeChecked("T")
	if err != nil {
		t.Fatal(err)
	}
	if x != y || x != "struct(int,optional(recursive#0))" {
		t.Fatalf("named %s, anonymous %s", x, y)
	}
	node := model(t, map[string]string{"a.x": "typedef struct { Node *next; } Node;"})
	if s, err := node.declShapeChecked("Node"); err != nil || s != "struct(optional(recursive#0))" {
		t.Fatalf("got %q, %v", s, err)
	}
}

func TestShapeTypedefInlineEnumDiscriminant(t *testing.T) {
	named := model(t, map[string]string{"a.x": "enum Kind { A = 0, B = 1 }; union U switch (Kind k) { case A: int a; case B: void; };"})
	inline := model(t, map[string]string{"a.x": "typedef enum { A = 0, B = 1 } Kind; union U switch (Kind k) { case A: int a; case B: void; };"})
	x, err := named.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	y, err := inline.declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	if x != y {
		t.Fatalf("%s != %s", y, x)
	}
}

// Equivalent spellings of one scalar hash alike; distinct widths do not.
func TestShapeCanonicalScalarSpellings(t *testing.T) {
	a := model(t, map[string]string{"a.x": "struct S { unsigned r; };"})
	b := model(t, map[string]string{"a.x": "struct S { unsigned int r; };"})
	x, err := a.declShapeChecked("S")
	if err != nil {
		t.Fatal(err)
	}
	if y, _ := b.declShapeChecked("S"); x != y {
		t.Fatalf("%s != %s", x, y)
	}
	m := model(t, map[string]string{"a.x": "typedef unsigned int Weight; typedef int I32; typedef unsigned hyper U64; typedef hyper I64;"})
	for c, xdr := range map[string]string{"uint32_t": "Weight", "int32_t": "I32", "uint64_t": "U64", "int64_t": "I64"} {
		cs, err := argShape(m, c)
		if err != nil {
			t.Fatal(err)
		}
		xs, err := argShape(m, xdr)
		if err != nil {
			t.Fatal(err)
		}
		if cs != xs {
			t.Fatalf("%s hashes as %q, %s as %q", c, cs, xdr, xs)
		}
	}
	seen := map[string]string{}
	for _, c := range []string{"uint8_t", "uint16_t", "uint32_t", "uint64_t", "uint128_t", "int8_t", "int16_t", "int32_t", "int64_t", "int128_t", "bool"} {
		s, err := argShape(m, c)
		if err != nil {
			t.Fatal(err)
		}
		if prev, dup := seen[s]; dup {
			t.Fatalf("%s and %s share the shape %q", prev, c, s)
		}
		seen[s] = c
	}
}

// Program, version and procedure numbers are XDR unsigned 32-bit integers:
// a leading 0 is octal, 0x is hex.
func TestRPCNumbersUseXDRRadixAndUint32(t *testing.T) {
	var _ uint32 = Version{}.Number
	var _ map[uint32]*Version = Program{}.Versions
	var _ map[uint32]Proc = Version{}.Procs
	var _ uint32 = ProcedureDigest{}.Version
	var _ uint32 = ProcedureDigest{}.Procedure
	m := newModel()
	if err := Parse("program P { version V { void a(void) = 0x80000000; void b(void) = 010; void c(void) = 0; } = 017; } = 010;", m, "a.x"); err != nil {
		t.Fatal(err)
	}
	p := m.Programs["P"]
	if p.Number != 8 {
		t.Fatalf("program 010 parsed as %d", p.Number)
	}
	v := p.Versions[15]
	if v == nil {
		t.Fatalf("version 017 is not 15: %v", sortedIntKeys(p.Versions))
	}
	if v.Procs[0x80000000].Name != "a" || v.Procs[8].Name != "b" || v.Procs[0].Name != "c" {
		t.Fatalf("procedures: %v", sortedIntKeys(v.Procs))
	}
	for _, src := range []string{
		"program P { version V { void a(void) = 0x100000000; } = 1; } = 1;",
		"program P { version V { void a(void) = -1; } = 1; } = 1;",
		"program P { version V { void a(void) = 08; } = 1; } = 1;",
		"program P { version V { void a(void) = 1; } = 0x100000000; } = 1;",
		"program P { version V { void a(void) = 1; } = 09; } = 1;",
		"program P { version V { void a(void) = 1; } = 1; } = 019;",
	} {
		if err := Parse(src, newModel(), "a.x"); err == nil {
			t.Fatalf("accepted %s", src)
		}
	}
}

// A constant alias is resolved where the constant that holds it is declared,
// not where the alias is used: hogd.S uses root N = BASE, which is root BASE,
// whatever hogd declares under that name.
func TestShapeConstantAliasResolvesInDeclaringNamespace(t *testing.T) {
	src := func(base string) map[string]string {
		return map[string]string{"a.x": "const BASE = " + base + "; const N = BASE;\nnamespace hogd { const BASE = 8; struct S { opaque data[N]; }; }"}
	}
	got, err := model(t, src("4")).declShapeChecked("hogd.S")
	if err != nil {
		t.Fatal(err)
	}
	if got != "struct(fixed[4](opaque))" {
		t.Fatalf("got %s, want struct(fixed[4](opaque))", got)
	}
	moved, err := model(t, src("5")).declShapeChecked("hogd.S")
	if err != nil {
		t.Fatal(err)
	}
	if moved == got {
		t.Fatal("changing the root constant the alias names left the shape unchanged")
	}
}

// Each hop of an alias chain is resolved from the namespace of the constant
// that wrote it, out through its enclosing namespaces.
func TestShapeConstantAliasChainAcrossNamespaces(t *testing.T) {
	m := model(t, map[string]string{"a.x": "const W = 3;\nnamespace a { const W = 7; const N = W; }\nnamespace b { const W = 9; const M = N; struct S { opaque d[M]; }; }"})
	got, err := m.declShapeChecked("b.S")
	if err != nil {
		t.Fatal(err)
	}
	if got != "struct(fixed[7](opaque))" {
		t.Fatalf("got %s, want struct(fixed[7](opaque))", got)
	}
}

// A constant no enclosing namespace declares, with two declarations
// elsewhere, is a problem rather than a pick.
func TestShapeConstantAmbiguousAcrossNamespaces(t *testing.T) {
	m := model(t, map[string]string{"a.x": "namespace a { const N = 1; }\nnamespace b { const N = 2; }\nnamespace c { struct S { opaque d[N]; }; }"})
	if s, err := m.declShapeChecked("c.S"); err == nil {
		t.Fatalf("ambiguous constant gave %s", s)
	}
}

// A constant cycle is a problem, never a value.
func TestShapeConstantCycleIsProblem(t *testing.T) {
	m := model(t, map[string]string{"a.x": "const A = B; const B = A; struct S { opaque d[A]; };"})
	if s, err := m.declShapeChecked("S"); err == nil {
		t.Fatalf("constant cycle gave %s", s)
	}
}

// Integer literals follow XDR: 0x hex, a leading 0 octal, else decimal, with
// ' separators. 0b and 0o are not XDR and are problems.
func TestShapeIntegerLiteralsUseXDRRadix(t *testing.T) {
	for lit, want := range map[string]string{"010": "8", "0x10": "16", "0X10": "16", "1'6": "16", "16": "16", "0": "0"} {
		m := model(t, map[string]string{"a.x": "struct S { opaque d[" + lit + "]; };"})
		got, err := m.declShapeChecked("S")
		if err != nil {
			t.Fatalf("%s: %v", lit, err)
		}
		if got != "struct(fixed["+want+"](opaque))" {
			t.Fatalf("%s: got %s", lit, got)
		}
	}
	for _, lit := range []string{"0b10", "0B10", "0o7", "0O7", "08", "1_000"} {
		m := model(t, map[string]string{"a.x": "const N = " + lit + "; struct S { opaque d[N]; };"})
		if s, err := m.declShapeChecked("S"); err == nil {
			t.Fatalf("%s was accepted: %s", lit, s)
		}
	}
}

// `<>` is the maximum bound, 2^32-1, so spelling it out encodes the same.
func TestShapeOmittedAndMaximumBoundsAgree(t *testing.T) {
	want := model(t, map[string]string{"a.x": "struct S { string s<>; opaque o<>; int a<>; };"}).declShape("S")
	for _, b := range []string{"0xffffffff", "0xFFFFFFFF", "4294967295", "037777777777", "4'294'967'295", "kMax"} {
		m := model(t, map[string]string{"a.x": "const kMax = 0xffffffff; struct S { string s<" + b + ">; opaque o<" + b + ">; int a<" + b + ">; };"})
		got, err := m.declShapeChecked("S")
		if err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		if got != want {
			t.Fatalf("%s: %s != %s", b, got, want)
		}
	}
	if smaller := model(t, map[string]string{"a.x": "struct S { string s<0xfffffffe>; opaque o<>; int a<>; };"}).declShape("S"); smaller == want {
		t.Fatal("a smaller bound has the shape of the maximum")
	}
	for _, b := range []string{"<0x100000000>", "<-1>", "[0x100000000]", "[-1]"} {
		m := model(t, map[string]string{"a.x": "struct S { opaque o" + b + "; };"})
		if s, err := m.declShapeChecked("S"); err == nil {
			t.Fatalf("bound %s was accepted: %s", b, s)
		}
	}
}

// A discriminant may reach its enum through any number of typedefs.
func TestShapeDiscriminantThroughLongTypedefChain(t *testing.T) {
	var b strings.Builder
	b.WriteString("enum K { A = 0, B = 1 };\ntypedef K T0;\n")
	const n = 40
	for i := 1; i <= n; i++ {
		b.WriteString("typedef T" + strconv.Itoa(i-1) + " T" + strconv.Itoa(i) + ";\n")
	}
	b.WriteString("union U switch (T" + strconv.Itoa(n) + " k) { case A: int a; case B: void; };")
	got, err := model(t, map[string]string{"a.x": b.String()}).declShapeChecked("U")
	if err != nil {
		t.Fatal(err)
	}
	direct := model(t, map[string]string{"a.x": "enum K { A = 0, B = 1 }; union U switch (K k) { case A: int a; case B: void; };"}).declShape("U")
	if got != direct {
		t.Fatalf("%s != %s", got, direct)
	}
}

// An enum member is an integer constant wherever one may be written, so it
// may bound an array; goxdr generates a 16-byte array for this.
func TestShapeEnumMemberAsBound(t *testing.T) {
	want := model(t, map[string]string{"a.x": "struct S { opaque b[16]; opaque v<16>; };"}).declShape("S")
	for _, src := range []string{
		"enum Size { LIMIT = 16 }; typedef opaque Bytes[LIMIT]; struct S { Bytes b; opaque v<LIMIT>; };",
		"const SIXTEEN = 0x10; enum Size { LIMIT = SIXTEEN }; struct S { opaque b[LIMIT]; opaque v<LIMIT>; };",
		"enum Size { LIMIT = 16 }; const N = LIMIT; struct S { opaque b[N]; opaque v<N>; };",
		"namespace a { enum Size { LIMIT = 16 }; } namespace a { namespace b { struct S { opaque b[LIMIT]; opaque v<LIMIT>; }; } }",
	} {
		m := model(t, map[string]string{"a.x": src})
		key := "S"
		if strings.Contains(src, "namespace") {
			key = "a.b.S"
		}
		got, err := m.declShapeChecked(key)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got != want {
			t.Fatalf("%s: %s != %s", src, got, want)
		}
	}
	for _, src := range []string{
		// Two enums declare the member: ambiguous.
		"namespace a { enum E { LIMIT = 1 }; } namespace b { enum F { LIMIT = 2 }; } struct S { opaque b[LIMIT]; };",
		// A constant and a member of one name in one namespace: ambiguous.
		"const LIMIT = 1; enum E { LIMIT = 2 }; struct S { opaque b[LIMIT]; };",
		// Members defined in terms of each other.
		"enum E { A = B, B = A }; struct S { opaque b[A]; };",
	} {
		if s, err := model(t, map[string]string{"a.x": src}).declShapeChecked("S"); err == nil {
			t.Fatalf("%s was accepted: %s", src, s)
		}
	}
}

// A constant naming a case is resolved where the constant is declared, where
// the discriminant enum's member is visible, before any namespace elsewhere:
// another namespace's constant of the member's name must not capture it.
func TestShapeUnionLabelAliasResolvesInDeclaringScope(t *testing.T) {
	api := "namespace api { enum E { OK = 0, BAD = 1 }; const SUCCESS = OK; union U switch (E e) { case SUCCESS: int x; case BAD: void; }; }"
	const want = "union(enum(0,1);0=>int,1=>void)"
	for _, files := range []map[string]string{
		{"api.x": api},
		{"api.x": api, "other.x": "namespace other { const OK = 7; }"},
		// The alias is declared at the root, where neither OK is visible:
		// the discriminant's own case still wins over the other namespace.
		{"api.x": strings.Replace(api, "const SUCCESS = OK;", "", 1), "root.x": "const SUCCESS = OK;", "other.x": "namespace other { const OK = 7; }"},
	} {
		got, err := model(t, files).declShapeChecked("api.U")
		if err != nil {
			t.Fatalf("%v: %v", files, err)
		}
		if got != want {
			t.Fatalf("%v: got %s want %s", files, got, want)
		}
	}
	for _, src := range []string{
		// The alias ends at a member of another enum.
		"namespace api { enum E { OK = 0, BAD = 1 }; enum F { FINE = 0 }; const SUCCESS = FINE; union U switch (E e) { case SUCCESS: int x; case BAD: void; }; }",
		// Two members of one name are visible where the alias is declared.
		"namespace api { enum E { OK = 0, BAD = 1 }; enum F { OK = 5 }; const SUCCESS = OK; union U switch (E e) { case SUCCESS: int x; case BAD: void; }; }",
		// An int discriminant: the alias ends at an enum member, which the
		// label rules do not accept, rather than another namespace's constant.
		"namespace api { enum E { OK = 0 }; const SUCCESS = OK; union U switch (int e) { case SUCCESS: int x; default: void; }; } namespace other { const OK = 7; }",
	} {
		if s, err := model(t, map[string]string{"a.x": src}).declShapeChecked("api.U"); err == nil {
			t.Fatalf("%s was accepted: %s", src, s)
		}
	}
}
