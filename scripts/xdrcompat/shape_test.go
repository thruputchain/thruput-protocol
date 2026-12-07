package main

import "testing"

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
