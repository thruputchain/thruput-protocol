package main

import (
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
