package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func model(t *testing.T, files map[string]string) *Model {
	t.Helper()
	m := newModel()
	for _, path := range sortedKeys(files) {
		if err := Parse(files[path], m, path); err != nil {
			t.Fatal(err)
		}
	}
	return m
}
func pair(t *testing.T, base, head string) (*Model, *Model) {
	t.Helper()
	return model(t, map[string]string{"wire.x": base}), model(t, map[string]string{"wire.x": head})
}
func fixture(t *testing.T, rule, outcome, rev string) *Model {
	t.Helper()
	p := filepath.Join("testdata", rule, outcome, rev+".x")
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return model(t, map[string]string{p: string(b)})
}

// noPullRequestEnv blanks the variables that make the wrapper post a comment.
// The suite itself runs inside pull request builds, and a test must never
// write to the pull request it is running under.
func noPullRequestEnv() []string {
	return append(os.Environ(), "GITHUB_EVENT_NAME=", "PR_NUMBER=", "GH_TOKEN=")
}
func core(fs []Finding) [][4]string {
	o := make([][4]string, len(fs))
	for i, f := range fs {
		o[i] = [4]string{f.Rule, f.Subject, f.Detail, f.Remedy}
	}
	return o
}
func exact(t *testing.T, got []Finding, want ...[4]string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(core(got), want) {
		t.Fatalf("findings mismatch\n got: %#v\nwant: %#v", core(got), want)
	}
}

// The remedies more than one test expects.
const (
	remedyR1       = "same number with a new layout is a SILENT break. Add a new procedure number, or declare P version 2 (R6)."
	remedyR3Struct = "XDR is positional; a decoder cannot skip or reorder. Define a new struct and reach it from a new procedure."
	remedyR3Union  = "union discriminants, case values, arm payloads, and default payloads are wire layout; define a new union and procedure/version"
	remedyR4       = "never renumber an existing case; append a new one"
	remedyR8       = "program numbers identify a service on the wire; allocate a distinct number (two versions of one program may share it)"
)

func TestOriginalRuleFixturesAreExact(t *testing.T) {
	cases := []struct {
		rule string
		want [4]string
	}{
		{"r1", [4]string{"R1", "P.P1 proc 1 (call)", "signature changed\n         was: int call(int)\n         now: hyper call(int)", remedyR1}},
		{"r2", [4]string{"R2", "P.P1 proc 1", "number reused: old_name -> reused", "allocate a new procedure number instead"}},
		{"r3", [4]string{"R3", "struct Payload", "added \"int second\"", remedyR3Struct}},
		{"r4", [4]string{"R4", "enum State", "case DONE renumbered 1 -> 2", remedyR4}},
		// Not a rule of its own since R5 was withdrawn, but dropping a default
		// arm is still a layout change, and it is the direction that stays a
		// break: a message an old peer could decode becomes one it cannot.
		{"default_arm_removal", [4]string{"R3", "union Result", "wire layout changed\n         was: union(enum;0=>int,default=>void)\n         now: union(enum;0=>int)", remedyR3Union}},
		{"r7", [4]string{"R7", "program P (0x1001)", "program was deleted outright", "deprecate across a release before removing; peers still call it"}},
		{"r8", [4]string{"R8", "program number 0x1001", "new owner(s) B make the owner set: A, B", remedyR8}},
	}
	for _, tc := range cases {
		t.Run(tc.rule+" fail", func(t *testing.T) {
			got := Check(fixture(t, tc.rule, "fail", "base"), fixture(t, tc.rule, "fail", "head"))
			// Removing the default changes the union's own layout and, through
			// it, the signature of every procedure carrying the union.
			if tc.rule == "default_arm_removal" {
				exact(t, got,
					[4]string{"R1", "P.P1 proc 1 (call)", "signature changed\n         was: union(enum;0=>int,default=>void) call()\n         now: union(enum;0=>int) call()", remedyR1},
					tc.want,
				)
				return
			}
			if tc.rule == "r8" {
				exact(t, got, tc.want, [4]string{"R8", "program B", "renumbered 0x1002 -> 0x1001", "program numbers are permanent; peers dial the old number"})
			} else {
				exact(t, got, tc.want)
			}
		})
		t.Run(tc.rule+" pass", func(t *testing.T) {
			exact(t, Check(fixture(t, tc.rule, "pass", "base"), fixture(t, tc.rule, "pass", "head")))
		})
	}
}

func TestTypedefWireLayouts(t *testing.T) {
	cases := [][2]string{
		{"typedef opaque Payload<16>;", "typedef string Payload<32>;"},
		{"typedef opaque Hash[32];", "typedef opaque Hash<32>;"},
		{"struct Item { int n; }; typedef Item MaybeItem;", "struct Item { int n; }; typedef Item *MaybeItem;"},
		{"typedef int Handle;", "typedef hyper Handle;"},
		// Declared text is byte-identical on both sides; only the resolved
		// bound moves. Guards against reporting the unresolved declaration,
		// which rendered as "int[MAXN] -> int[MAXN]" and read as a false
		// positive.
		{"const MAXN = 4; typedef int Arr[MAXN];", "const MAXN = 8; typedef int Arr[MAXN];"},
		// The bound is reached through a constant alias chain. Resolving only
		// one level leaves both sides as the alias name "BASE", identical, and
		// reports nothing despite the encoded width moving.
		{"const BASE = 4; const LIMIT = BASE; typedef int Arr[LIMIT];", "const BASE = 8; const LIMIT = BASE; typedef int Arr[LIMIT];"},
	}
	for _, c := range cases {
		b, h := pair(t, c[0], c[1])
		got := Check(b, h)
		if len(got) != 1 || got[0].Rule != "R3" || got[0].Subject != "typedef "+firstTypedef(b) || got[0].Remedy != "typedef layouts are part of every declaration that uses them; introduce a new type and procedure/version" {
			t.Fatalf("unexpected exact finding: %#v", core(got))
		}
		was := b.wireDecl(sortedKeys(b.Typedefs)[0], map[string]bool{})
		now := h.wireDecl(sortedKeys(h.Typedefs)[0], map[string]bool{})
		if got[0].Detail != "wire layout changed\n         was: "+was+"\n         now: "+now {
			t.Fatalf("detail: %q", got[0].Detail)
		}
		// A finding whose two rendered layouts are identical is unreadable:
		// it presents as a false positive even when the detection is correct.
		if was == now {
			t.Fatalf("rendered layouts are identical (%q); the message cannot show what changed", was)
		}
	}
}
func firstTypedef(m *Model) string { return m.Typedefs[sortedKeys(m.Typedefs)[0]].Name }

func TestConstantsResolveInBoundsAndEnums(t *testing.T) {
	b, h := pair(t, "const LIMIT = 16; struct Packet { opaque bytes[LIMIT]; };", "const LIMIT = 32; struct Packet { opaque bytes[LIMIT]; };")
	exact(t, Check(b, h), [4]string{"R3", "struct Packet", "resolved field layout changed through a referenced typedef or constant", remedyR3Struct})
	b, h = pair(t, "const DONE_VALUE = 1; enum State { READY = 0, DONE = DONE_VALUE };", "const DONE_VALUE = 2; enum State { READY = 0, DONE = DONE_VALUE };")
	exact(t, Check(b, h), [4]string{"R4", "enum State", "case DONE renumbered 1 -> 2", remedyR4})
}

func TestUnionLayoutAndArmOrder(t *testing.T) {
	b, h := pair(t, "union Choice switch (int kind) { case 0: int n; default: void; };", "union Choice switch (bool kind) { case 1: hyper n; default: int fallback; };")
	exact(t, Check(b, h), [4]string{"R3", "union Choice", "wire layout changed\n         was: union(int;0=>int,default=>void)\n         now: union(bool;1=>hyper,default=>int)", remedyR3Union})
	b, h = pair(t, "union Choice switch (int kind) { case 0: int n; case 1: hyper h; default: void; };", "union Choice switch (int kind) { case 1: hyper h; case 0: int n; default: void; };")
	exact(t, Check(b, h))
}

// R5 required a `default:` arm on every union crossing a service boundary. It
// was withdrawn because the remedy caused the failure it claimed to prevent: a
// `default: void` decodes zero bytes, so a peer meeting a discriminant added
// after it was built consumes nothing and then reads the following fields out
// of the sender's payload. A missing default is a clean decode error, which is
// what should happen. Adding a default must stay a reportable layout change,
// and a union without one must stay silent.
func TestMissingDefaultArmIsNotAFinding(t *testing.T) {
	boundary := "union U switch (int k) { case 0: int n; };" +
		"program P { version P1 { U call(int)=1; }=1; }=1;"

	// Newly declared and reachable from a program: the exact shape R5 fired on.
	exact(t, Check(model(t, map[string]string{"wire.x": "program P { version P1 { int call(int)=1; }=1; }=1;"}),
		model(t, map[string]string{"wire.x": boundary})),
		[4]string{"R1", "P.P1 proc 1 (call)", "signature changed\n         was: int call(int)\n         now: U call(int)", remedyR1})

	// Unchanged across revisions: nothing to say about it at all.
	b, h := pair(t, boundary, boundary)
	exact(t, Check(b, h))

	// Adding one is still a layout change, so the tool keeps reporting it and
	// the sweep it would trigger stays visible rather than looking free.
	withDefault := "union U switch (int k) { case 0: int n; default: void; };" +
		"program P { version P1 { U call(int)=1; }=1; }=1;"
	got := Check(model(t, map[string]string{"wire.x": boundary}), model(t, map[string]string{"wire.x": withDefault}))
	if len(got) == 0 {
		t.Fatal("adding a default arm changes the union layout and must still report")
	}
	for _, f := range got {
		if f.Rule == "R5" {
			t.Fatalf("R5 was withdrawn but still fires: %#v", f)
		}
	}
}

func TestProcedureQualifiersAreWireSignificant(t *testing.T) {
	b, h := pair(t, "program P { version P1 { void send(opaque[16]) = 1; opaque[8] receive(void) = 2; } = 1; } = 0x1001;", "program P { version P1 { void send(opaque<32>) = 1; opaque<8> receive(void) = 2; } = 1; } = 0x1001;")
	got := Check(b, h)
	if len(got) != 2 {
		t.Fatalf("got %#v", core(got))
	}
	if got[0].Rule != "R1" || got[0].Subject != "P.P1 proc 1 (send)" || got[0].Detail != "signature changed\n         was: void send(opaque[16])\n         now: void send(opaque<32>)" {
		t.Fatalf("send: %#v", core(got))
	}
	if got[1].Subject != "P.P1 proc 2 (receive)" || got[1].Detail != "signature changed\n         was: opaque[8] receive()\n         now: opaque<8> receive()" {
		t.Fatalf("receive: %#v", core(got))
	}
	for _, f := range got {
		if f.Remedy != remedyR1 {
			t.Fatalf("remedy %q", f.Remedy)
		}
	}
}

func TestNamespacesDoNotOverwriteAndRenameAloneIsQuiet(t *testing.T) {
	base := model(t, map[string]string{"a.x": "namespace A { struct Item { int value; }; }", "b.x": "namespace B { struct Item { int value; }; }"})
	head := model(t, map[string]string{"a.x": "namespace A { struct Item { hyper value; }; }", "b.x": "namespace B { struct Item { int value; }; }"})
	exact(t, Check(base, head), [4]string{"R3", "struct Item", "removed \"int value\"; added \"hyper value\"", remedyR3Struct})
	base = model(t, map[string]string{"a.x": "namespace Old { struct Item { int value; }; }"})
	head = model(t, map[string]string{"a.x": "namespace New { struct Item { int value; }; }"})
	exact(t, Check(base, head))
	base = model(t, map[string]string{"old.x": "namespace Old { struct Unique { int value; }; }"})
	head = model(t, map[string]string{"new.x": "namespace New { struct Unique { hyper value; }; }"})
	exact(t, Check(base, head), [4]string{"R3", "struct Unique", "removed \"int value\"; added \"hyper value\"", remedyR3Struct})
}

func TestAmbiguousDuplicatesAreErrors(t *testing.T) {
	cases := map[string]string{"declaration": "struct Item { int n; }; struct Item { hyper n; };", "program": "program P { version P1 { void a(void)=1; }=1; }=1; program P { version P2 { void b(void)=2; }=2; }=2;", "version": "program P { version P1 { void a(void)=1; }=1; version PAgain { void b(void)=2; }=1; }=1;", "procedure": "program P { version P1 { void a(void)=1; void b(void)=1; }=1; }=1;"}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if err := Parse(src, newModel(), "dup.x"); err == nil || !strings.Contains(err.Error(), "duplicate") {
				t.Fatalf("expected duplicate error, got %v", err)
			}
		})
	}
	// The sanctioned arrangement is the same program number and identity split into distinct versions.
	m := newModel()
	if err := Parse("program Repair { version Repair1 { void a(void)=1; }=1; }=0x2233cccc;", m, "repair_deprecated.x"); err != nil {
		t.Fatal(err)
	}
	if err := Parse("program Repair { version Repair2 { void b(void)=2; }=2; }=0x2233cccc;", m, "repair.x"); err != nil {
		t.Fatal(err)
	}
	if len(m.Programs) != 1 || len(m.Programs["Repair"].Versions) != 2 {
		t.Fatalf("bad merge: %#v", m.Programs)
	}
}

func TestR8OwnerSetGrandfathering(t *testing.T) {
	baseSrc := "program SchedDb { version A1 { void a(void)=1; }=1; }=0x7ee79998; program SchedEvent { version B1 { void b(void)=1; }=1; }=0x7ee79998;" +
		" program AuthMempool { version C1 { void c(void)=1; }=1; }=0x8aa87aa7; program Wallet { version D1 { void d(void)=1; }=1; }=0x8aa87aa7;"
	b, h := pair(t, baseSrc, baseSrc+" program Attacker { version X1 { void x(void)=1; }=1; }=0x7ee79998;")
	exact(t, Check(b, h), [4]string{"R8", "program number 0x7ee79998", "new owner(s) Attacker make the owner set: Attacker, SchedDb, SchedEvent", remedyR8})
	// Existing exact owner sets remain grandfathered.
	b, h = pair(t, baseSrc, baseSrc)
	exact(t, Check(b, h))
}

func TestParserHandlesAnonymousInlineAggregates(t *testing.T) {
	m := model(t, map[string]string{"inline.x": "struct Envelope { union switch (int version) { case 0: struct { int count; opaque digest[32]; } v0; default: void; } body; };"})
	d := m.Structs["Envelope"]
	if d == nil || len(d.Fields) != 1 || !strings.Contains(d.Fields[0].Type.String(), "struct{int;opaque[32]}") {
		t.Fatalf("not preserved: %#v", d)
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	b, e := c.CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %v: %s", args, e, b)
	}
	return strings.TrimSpace(string(b))
}
func TestLoadRevisionExcludesNestedTestdata(t *testing.T) {
	d := gateRepo(t)
	if err := os.WriteFile(filepath.Join(d, "real.x"), []byte("struct Real { int n; };"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d, "scripts/xdrcompat/testdata"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "scripts/xdrcompat/testdata/fake.x"), []byte("struct Fake { int n; };"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, d, "add", ".")
	git(t, d, "commit", "-m", "fixture")
	m, err := LoadRevision(d, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Structs) != 1 || m.Structs["Real"] == nil {
		t.Fatalf("loaded fixtures: %#v", m.Structs)
	}
}

func TestParseFailureExitsTwoAndFailsCIWrapper(t *testing.T) {
	d := gateRepo(t)
	commitFile(t, d, "bad.x", "struct Broken { int value;")

	binary := filepath.Join(t.TempDir(), "xdrcompat")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, output)
	}
	cmd := exec.Command(binary, "--repo", d, "--base", "HEAD", "--head", "HEAD")
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 || !strings.Contains(string(output), "error:") {
		t.Fatalf("CLI should exit 2: err=%v output=%s", err, output)
	}

	wrapper := exec.Command("bash", "ci-wrapper.sh", d, "HEAD", "HEAD")
	wrapper.Env = noPullRequestEnv()
	output, err = wrapper.CombinedOutput()
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 || !strings.Contains(string(output), "error:") {
		t.Fatalf("wrapper should preserve operational failure: err=%v output=%s", err, output)
	}
}

func TestCIWrapperKeepsFindingsAdvisoryAndInitialPushUsesEmptyTree(t *testing.T) {
	d := gateRepo(t)
	base := commitFile(t, d, "wire.x", "program P { version P1 { int call(int)=1; }=1; }=1;")
	commitFile(t, d, "wire.x", "program P { version P1 { hyper call(int)=1; }=1; }=1;")
	cmd := exec.Command("bash", "ci-wrapper.sh", d, base, "HEAD")
	cmd.Env = noPullRequestEnv()
	output, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "1 wire-compatibility violation(s)") {
		t.Fatalf("findings should be logged but advisory: err=%v output=%s", err, output)
	}
	workflow, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "cpp.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(workflow)
	if !strings.Contains(text, "git hash-object -t tree /dev/null") || strings.Contains(text, `base="${head}^"`) || strings.Contains(text, "continue-on-error: true") {
		t.Fatalf("initial-push/error policy regressed:\n%s", text)
	}
}

func TestFindingsCarrySourceOrigins(t *testing.T) {
	base := model(t, map[string]string{
		"types.x": "struct Packet { int n; }; enum State { READY=0, DONE=1 }; union Choice switch (int k) { case 0: int n; default: void; };",
		"rpc.x":   "program P { version P1 { int call(int)=1; }=1; }=1;",
		"gone.x":  "program Gone { version G1 { void ping(void)=1; }=1; }=2;",
	})
	head := model(t, map[string]string{
		"types.x": "struct Packet { hyper n; }; enum State { READY=0, DONE=2 }; union Choice switch (bool k) { case 0: int n; default: void; };",
		"rpc.x":   "program P { version P1 { hyper call(int)=1; }=1; }=1;",
	})
	findings := Check(base, head)
	want := map[string][2]string{
		"P.P1 proc 1 (call)": {"rpc.x", "rpc.x"}, "program Gone (0x2)": {"gone.x", ""},
		"struct Packet": {"types.x", "types.x"}, "enum State": {"types.x", "types.x"}, "union Choice": {"types.x", "types.x"},
	}
	for _, f := range findings {
		origins, ok := want[f.Subject]
		if !ok {
			t.Fatalf("unrelated finding: %#v", f)
		}
		if f.BaseOrigin != origins[0] || f.HeadOrigin != origins[1] {
			t.Fatalf("origins for %s: %#v", f.Subject, f)
		}
		delete(want, f.Subject)
	}
	if len(want) != 0 {
		t.Fatalf("missing findings: %#v", want)
	}
}

// A constant cycle is malformed input, but resolution must terminate rather
// than loop, and must do so deterministically.
func TestConstantCycleTerminates(t *testing.T) {
	m, _ := pair(t, "const A = B; const B = A; typedef int Arr[A];", "const A = B; const B = A; typedef int Arr[A];")
	done := make(chan string, 1)
	go func() { done <- m.constValue("", "A") }()
	select {
	case got := <-done:
		if got != "A" && got != "B" {
			t.Fatalf("cycle resolved to unexpected value %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("constValue did not terminate on a constant cycle")
	}
}

// An annotation whose message or title is not escaped is silently mangled or
// truncated by the runner, so a finding can appear on the pull request with
// the wrong text. Newlines end the command, and ':' and ',' end a property.
func TestAnnotationAnchorsToTheFirstOfSeveralOrigins(t *testing.T) {
	var out strings.Builder
	emitAnnotations(&out, []Finding{{Rule: "R8", Subject: "s", Detail: "d", Remedy: "r", HeadOrigin: "a.x, b.x"}})
	if !strings.HasPrefix(out.String(), "::warning file=a.x,title=") {
		t.Fatalf("want the first path as file=: %s", out.String())
	}
}

func TestAnnotationsEscapeAndAnchorToSource(t *testing.T) {
	var out strings.Builder
	emitAnnotations(&out, []Finding{
		{Rule: "R1", Subject: "P.P1 proc 1 (call)", Detail: "was: int\nnow: hyper",
			Remedy: "allocate a new number", BaseOrigin: "rpc.x", HeadOrigin: "rpc.x"},
		{Rule: "R7", Subject: "program Gone (0x2)", Detail: "deleted 50% of it",
			Remedy: "deprecate first", BaseOrigin: "gone.x"},
		{Rule: "R8", Subject: "number 0x1: A, B", Detail: "new owner", Remedy: "renumber"},
	})
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("one annotation per finding, on one line each:\n%s", out.String())
	}
	// The message ends at the newline, so newlines escape; ':' does not,
	// because the runner splits the message off at the first '::' pair.
	if lines[0] != "::warning file=rpc.x,title=R1 P.P1 proc 1 (call)::was: int%0Anow: hyper%0A-> allocate a new number" {
		t.Fatalf("message escaping: %s", lines[0])
	}
	// A deleted declaration has no head origin; the annotation must still
	// anchor to where the reviewer can see what was removed.
	if !strings.HasPrefix(lines[1], "::warning file=gone.x,") || !strings.Contains(lines[1], "deleted 50%25 of it") {
		t.Fatalf("base-origin fallback and %% escaping: %s", lines[1])
	}
	// Unanchored findings must omit file= rather than emit an empty path.
	if strings.Contains(lines[2], "file=") || !strings.Contains(lines[2], "title=R8 number 0x1%3A A%2C B") {
		t.Fatalf("property escaping without an origin: %s", lines[2])
	}
}

// GitHub drops warning annotations past ten per step. The notice therefore has
// to fit *inside* the budget: emitting ten findings and then the notice makes
// the notice the eleventh, which is the one dropped, leaving the Files changed
// tab looking like exactly ten findings were found. The boundary either side of
// the cap is where that goes wrong, so all three cases are pinned here.
func TestAnnotationsAreCappedWithOverflowNotice(t *testing.T) {
	notice := "wire-compatibility violation(s) not annotated"
	for _, tc := range []struct {
		total    int
		withheld string // "" when everything fits and no notice is due
	}{
		{total: maxAnnotations},
		{total: maxAnnotations + 1, withheld: "2"},
		{total: maxAnnotations + 2, withheld: "3"},
	} {
		findings := make([]Finding, tc.total)
		for i := range findings {
			findings[i] = Finding{Rule: "R3", Subject: "struct S" + strconv.Itoa(i),
				Detail: "layout changed", Remedy: "define a new struct", HeadOrigin: "types.x"}
		}
		var out strings.Builder
		emitAnnotations(&out, findings)
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")

		// The invariant that matters: never exceed what GitHub will render.
		if len(lines) > maxAnnotations {
			t.Fatalf("%d findings emitted %d annotations, over the %d GitHub renders",
				tc.total, len(lines), maxAnnotations)
		}
		last := lines[len(lines)-1]
		if tc.withheld == "" {
			if len(lines) != tc.total || strings.Contains(out.String(), notice) {
				t.Fatalf("%d findings fit exactly and need no notice, got %d lines: %s",
					tc.total, len(lines), out.String())
			}
			continue
		}
		if len(lines) != maxAnnotations {
			t.Fatalf("%d findings should fill the budget, got %d lines", tc.total, len(lines))
		}
		if !strings.Contains(last, tc.withheld+" more "+notice) {
			t.Fatalf("%d findings: notice must survive and name the withheld count: %s",
				tc.total, last)
		}
		// The withheld count must square with what was actually annotated.
		if shown := len(lines) - 1; shown+mustAtoi(t, tc.withheld) != tc.total {
			t.Fatalf("%d findings: %d shown plus %s withheld does not add up",
				tc.total, shown, tc.withheld)
		}
	}
}
func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Findings are advisory, so the job stays green. That makes the reporting the
// only thing a reviewer ever sees, and a silent reporting path is the same as
// no checker at all.
func TestCIWrapperReportsFindingsWhereAReviewerLooks(t *testing.T) {
	d := gateRepo(t)
	base := commitFile(t, d, "wire.x", "program P { version P1 { int call(int)=1; }=1; }=1;")
	commitFile(t, d, "wire.x", "program P { version P1 { hyper call(int)=1; }=1; }=1;")

	summary := filepath.Join(t.TempDir(), "summary.md")
	cmd := exec.Command("bash", "ci-wrapper.sh", d, base, "HEAD")
	// Blank the pull request variables explicitly: this test must never post
	// a comment just because it happens to run inside a pull request build.
	cmd.Env = append(noPullRequestEnv(), "GITHUB_STEP_SUMMARY="+summary)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("findings stay advisory: err=%v output=%s", err, output)
	}
	if !strings.Contains(string(output), "::warning file=wire.x,title=R1 P.P1 proc 1 (call)::") {
		t.Fatalf("annotations must reach the runner:\n%s", output)
	}

	rendered, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	// The marker is what lets a repeated push edit one comment in place.
	for _, want := range []string{"<!-- xdrcompat-report -->", "advisory", "1 wire-compatibility violation(s)"} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("summary is missing %q:\n%s", want, rendered)
		}
	}

	workflow, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "cpp.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// Without the write permission the comment cannot be posted, and the
	// wrapper treats that as an operational failure rather than staying quiet.
	for _, want := range []string{"pull-requests: write", "PR_NUMBER:", "GH_TOKEN:"} {
		if !strings.Contains(string(workflow), want) {
			t.Fatalf("workflow is missing %q, so pull requests would go unreported", want)
		}
	}
}

// Only the comment is size-capped, because GitHub rejects an over-long one.
// The job summary must stay complete: the README promises it carries the full
// report, and the annotation overflow notice sends readers there for the
// findings it could not annotate. Truncating both leaves nowhere to read them.
func TestJobSummaryIsNotTruncatedWithTheComment(t *testing.T) {
	d := t.TempDir()
	git(t, d, "init")
	git(t, d, "config", "user.email", "test@example.com")
	git(t, d, "config", "user.name", "Test")
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d, "wire.x"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		git(t, d, "add", ".")
		git(t, d, "commit", "-m", "revision")
	}
	// Two findings in different programs, so the second is far enough into the
	// report to fall past a small cap.
	write("program A { version A1 { int call(int)=1; }=1; }=1;" +
		"program B { version B1 { int call(int)=1; }=1; }=2;")
	base := git(t, d, "rev-parse", "HEAD")
	write("program A { version A1 { hyper call(int)=1; }=1; }=1;" +
		"program B { version B1 { hyper call(int)=1; }=1; }=2;")

	summary := filepath.Join(t.TempDir(), "summary.md")
	cmd := exec.Command("bash", "ci-wrapper.sh", d, base, "HEAD")
	cmd.Env = append(noPullRequestEnv(),
		"GITHUB_STEP_SUMMARY="+summary, "XDRCOMPAT_MAX_COMMENT_BYTES=200")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("findings stay advisory: err=%v output=%s", err, output)
	}

	rendered, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rendered), "truncated at") {
		t.Fatalf("the summary must never be truncated:\n%s", rendered)
	}
	// Both findings have to survive, not just the one that fits the comment.
	for _, want := range []string{"A.A1 proc 1 (call)", "B.B1 proc 1 (call)"} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("summary lost %q to the comment's cap:\n%s", want, rendered)
		}
	}
}

func mustGate(t *testing.T, text string) *Gate {
	t.Helper()
	g, err := ParseGate(text)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestGateCatchesCollisionFromUngatedFile(t *testing.T) {
	base := model(t, map[string]string{"operator.x": "program Operator { version Operator1 { void ping(void)=1; }=1; }=0x20000000;"})
	head := model(t, map[string]string{
		"operator.x": "program Operator { version Operator1 { void ping(void)=1; }=1; }=0x20000000;",
		"other.x":    "program Other { version Other1 { void ping(void)=1; }=1; }=0x20000000;",
	})
	got := ApplyGate(mustGate(t, "gate operator.x\n"), Check(base, head))
	if len(got) != 1 || got[0].Rule != "R8" || !got[0].Gated || got[0].HeadOrigin != "operator.x, other.x" {
		t.Fatalf("want one gated R8 with both origins: %#v", got)
	}
}

func TestGateIgnoresUngatedFiles(t *testing.T) {
	base, head := pair(t, "struct S { int a; };", "struct S { hyper a; };")
	got := ApplyGate(mustGate(t, "gate operator.x\n"), Check(base, head))
	if len(got) == 0 || got[0].Rule != "R1" && got[0].Rule != "R3" {
		t.Fatalf("want a finding: %#v", got)
	}
	for _, f := range got {
		if f.Gated {
			t.Fatalf("wire.x is not gated: %#v", f)
		}
	}
}

func TestGateDropsRetiredVersion(t *testing.T) {
	base := model(t, map[string]string{"operator.x": "program Operator { version Operator1 { void ping(void)=1; }=1; version Operator2 { void ping(void)=1; }=2; }=0x20000000;"})
	head := model(t, map[string]string{"operator.x": "program Operator { version Operator2 { void ping(void)=1; }=2; }=0x20000000;"})
	if got := ApplyGate(mustGate(t, "gate operator.x\nretired 0x20000000 1 # drained\n"), Check(base, head)); len(got) != 0 {
		t.Fatalf("retired version must be dropped: %#v", got)
	}
	got := ApplyGate(mustGate(t, "gate operator.x\n"), Check(base, head))
	if len(got) != 1 || got[0].Rule != "R7" || got[0].Program != "Operator" || got[0].ProgramNumber == nil || *got[0].ProgramNumber != 0x20000000 || got[0].Version == nil || *got[0].Version != 1 || !got[0].Gated {
		t.Fatalf("want one gated R7 for Operator 1: %#v", got)
	}
}

func TestParseGate(t *testing.T) {
	g := mustGate(t, "# header\n\ngate operator.x  # trailing\nretired 0x20000000 1 # drained\n  retired 536870912 3 # superseded\n")
	if !g.Files["operator.x"] || len(g.Files) != 1 || !g.Retired[0x20000000][1] || !g.Retired[0x20000000][3] {
		t.Fatalf("parsed: %#v", g)
	}
	for _, bad := range []string{"frobnicate x.x\n", "gate\n", "retired 0x20000000\n", "retired 0x20000000 1\n", "retired 0x20000000 1 #\n", "retired 0x20000000 x # bad\n", "retired Operator 1 # bad\n", "allow-versions 0x20000000 3\n", "allow-versions 0x20000000 0 # bad\n", "gate a.x b.x\n", "gate program\n"} {
		if _, err := ParseGate(bad); err == nil {
			t.Fatalf("%q should be an error", bad)
		}
	}
}

func TestLoadGateReadsHeadRevision(t *testing.T) {
	d := gateRepo(t)
	first := commitFile(t, d, "a.x", "struct A { int a; };")
	g, err := LoadGate(d, first, first)
	if err != nil || len(g.Files) != 0 {
		t.Fatalf("missing file is an empty gate: %v %#v", err, g)
	}
	commitFile(t, d, gateFile, "gate a.x\n")
	if g, err = LoadGate(d, first, "HEAD"); err != nil || !g.Files["a.x"] {
		t.Fatalf("gate at head: %v %#v", err, g)
	}
	// The working copy is never read.
	if err := os.WriteFile(filepath.Join(d, gateFile), []byte("gate b.x\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if g, err = LoadGate(d, first, "HEAD"); err != nil || g.Files["b.x"] {
		t.Fatalf("working copy leaked: %v %#v", err, g)
	}
	if _, err = LoadGate(d, first, "no-such-ref"); err == nil {
		t.Fatal("a bad ref is an error, not an empty gate")
	}
}

func TestCIWrapperFailsOnGatedFinding(t *testing.T) {
	d := gateRepo(t)
	commitFile(t, d, gateFile, "gate gated.x\n")
	base := commitFile(t, d, "gated.x", "program G { version G1 { int call(int)=1; }=1; }=1;")
	commitFile(t, d, "gated.x", "program G { version G1 { hyper call(int)=1; }=1; }=1;")

	wrapper, err := filepath.Abs("ci-wrapper.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", wrapper, d, base, "HEAD")
	cmd.Dir = t.TempDir()
	cmd.Env = noPullRequestEnv()
	summary := filepath.Join(t.TempDir(), "summary.md")
	cmd.Env = append(noPullRequestEnv(), "GITHUB_STEP_SUMMARY="+summary)
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("a gated finding must fail the wrapper with exit 3: err=%v output=%s", err, output)
	}
	if !strings.Contains(string(output), "::error file=gated.x,title=R1 ") {
		t.Fatalf("gated findings must annotate as errors:\n%s", output)
	}
	for _, want := range []string{"[gated] ", "R1"} {
		if !strings.Contains(string(output), want) {
			t.Fatalf("output is missing %q:\n%s", want, output)
		}
	}

	rendered, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### XDR evolution rules\n", ":x: XDR evolution rules: a gated program changed incompatibly."} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("summary is missing %q:\n%s", want, rendered)
		}
	}
}

func gateRepo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	git(t, d, "init")
	git(t, d, "config", "user.email", "test@example.com")
	git(t, d, "config", "user.name", "Test")
	return d
}

func commitFile(t *testing.T, d, name, content string) string {
	t.Helper()
	if content == "" {
		git(t, d, "rm", "-q", name)
	} else {
		if err := os.WriteFile(filepath.Join(d, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		git(t, d, "add", ".")
	}
	git(t, d, "commit", "-m", "change "+name)
	return git(t, d, "rev-parse", "HEAD")
}

func TestLoadGateUnionsBaseAndHead(t *testing.T) {
	d := gateRepo(t)
	base := commitFile(t, d, gateFile, "gate operator.x\n")
	removedLine := commitFile(t, d, gateFile, "gate other.x\n")
	deleted := commitFile(t, d, gateFile, "")

	// The head deletes the gate file: the base's gate still applies.
	g, err := LoadGate(d, base, deleted)
	if err != nil || !g.Files["operator.x"] {
		t.Fatalf("deleting rpc-gate.txt must not ungate: %v %#v", err, g)
	}
	// The head drops the line: still gated, and the head's own lines count too.
	g, err = LoadGate(d, base, removedLine)
	if err != nil || !g.Files["operator.x"] || !g.Files["other.x"] {
		t.Fatalf("union of base and head: %v %#v", err, g)
	}
	// Base without the file contributes nothing; head-only additions count.
	g, err = LoadGate(d, deleted, removedLine)
	if err != nil || !g.Files["other.x"] || g.Files["operator.x"] {
		t.Fatalf("head-only gate: %v %#v", err, g)
	}
	if _, err = LoadGate(d, "no-such-ref", base); err == nil {
		t.Fatal("a bad base ref is an error")
	}
}

func TestLoadGateRetiredComesFromHeadOnly(t *testing.T) {
	d := gateRepo(t)
	base := commitFile(t, d, "rpc-gate.txt", "gate operator.x\nretired 0x20000000 7 # old\n")
	head := commitFile(t, d, "rpc-gate.txt", "gate operator.x\nretired 0x20000000 1 # drained\n")
	g, err := LoadGate(d, base, head)
	if err != nil || !g.Retired[0x20000000][1] || g.Retired[0x20000000][7] {
		t.Fatalf("retired is head-only: %v %#v", err, g)
	}

	// Adding the retired line in the same change drops the R7 finding.
	old := model(t, map[string]string{"operator.x": "program Operator { version Operator1 { void ping(void)=1; }=1; version Operator2 { void ping(void)=1; }=2; }=0x20000000;"})
	cur := model(t, map[string]string{"operator.x": "program Operator { version Operator2 { void ping(void)=1; }=2; }=0x20000000;"})
	if got := ApplyGate(g, Check(old, cur)); len(got) != 0 {
		t.Fatalf("retired from head must drop the finding: %#v", got)
	}
}

func TestGateCoversEveryOriginOfAProgram(t *testing.T) {
	repair := "program Repair { version Repair%d { void ping(void)=1; }=%d; }=0x2233cccc;"
	base := model(t, map[string]string{
		"repair_deprecated.x": fmt.Sprintf(repair, 1, 1),
		"repair.x":            fmt.Sprintf(repair, 2, 2),
	})
	head := model(t, map[string]string{
		"repair_deprecated.x": fmt.Sprintf(repair, 1, 1),
		"repair.x":            fmt.Sprintf(repair, 2, 2),
		"intruder.x":          "program Intruder { version Intruder1 { void ping(void)=1; }=1; }=0x2233cccc;",
	})
	// repair_deprecated.x sorts first or second depending on the parse order;
	// gating either file must catch the collision.
	for _, file := range []string{"repair_deprecated.x", "repair.x"} {
		got := ApplyGate(mustGate(t, "gate "+file+"\n"), Check(base, head))
		if len(got) != 1 || got[0].Rule != "R8" || !got[0].Gated {
			t.Fatalf("gate %s: want one gated R8: %#v", file, got)
		}
	}
}

func TestRetirementIsKeyedByProgramNumber(t *testing.T) {
	base := model(t, map[string]string{
		"a.x": "namespace A { program P { version P1 { void ping(void)=1; }=1; version P2 { void ping(void)=1; }=2; }=0x20000001; }",
		"b.x": "namespace B { program P { version P1 { void ping(void)=1; }=1; version P2 { void ping(void)=1; }=2; }=0x20000002; }",
	})
	head := model(t, map[string]string{
		"a.x": "namespace A { program P { version P2 { void ping(void)=1; }=2; }=0x20000001; }",
		"b.x": "namespace B { program P { version P2 { void ping(void)=1; }=2; }=0x20000002; }",
	})
	got := ApplyGate(mustGate(t, "gate a.x\ngate b.x\nretired 0x20000001 1 # drained\n"), Check(base, head))
	if len(got) != 1 || got[0].ProgramNumber == nil || *got[0].ProgramNumber != 0x20000002 || !got[0].Gated {
		t.Fatalf("retiring A's version must leave B's finding: %#v", got)
	}
}

func TestGatedFindingsAnnotateFirstAsErrors(t *testing.T) {
	var findings []Finding
	for i := 0; i < 12; i++ {
		findings = append(findings, Finding{Rule: "R1", Subject: "s", Detail: "d", Remedy: "r", HeadOrigin: "wire.x"})
	}
	findings = append(findings, Finding{Rule: "R3", Subject: "gated", Detail: "d", Remedy: "r", HeadOrigin: "operator.x", Gated: true})
	var b strings.Builder
	emitAnnotations(&b, findings)
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if !strings.HasPrefix(lines[0], "::error file=operator.x,title=R3 gated") {
		t.Fatalf("gated finding must lead as an error:\n%s", b.String())
	}
	if strings.Count(b.String(), "::error") != 1 {
		t.Fatalf("only gated findings are errors:\n%s", b.String())
	}
}

func TestLoadGateWarnsAboutUnknownGatedFile(t *testing.T) {
	d := gateRepo(t)
	commitFile(t, d, "a.x", "struct A { int a; };")
	head := commitFile(t, d, gateFile, "gate a.x\ngate typo.x\n")
	g, err := LoadGate(d, head, head)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := MissingGatedFiles(d, g, head, head)
	if err != nil || len(missing) != 1 || missing[0] != "typo.x" {
		t.Fatalf("want typo.x reported: %v %v", err, missing)
	}
}

func TestGatedEnumGainingACaseIsGated(t *testing.T) {
	base := model(t, map[string]string{
		"operator.x": "enum Ready { STARTING = 0, READY = 1 };",
		"wire.x":     "enum Kind { A = 0 };",
	})
	head := model(t, map[string]string{
		"operator.x": "enum Ready { STARTING = 0, READY = 1, DRAINING = 2 }; enum Fresh { X = 0 };",
		"wire.x":     "enum Kind { A = 0, B = 1 };",
	})
	got := GatedCheck(mustGate(t, "gate operator.x\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R4" || got[0].Subject != "enum Ready" || !got[0].Gated || !strings.Contains(got[0].Detail, "DRAINING = 2 was added") {
		t.Fatalf("want one gated R4 for the added Ready case only: %#v", got)
	}
	if got := GatedCheck(mustGate(t, "gate other.x\n"), base, head); len(got) != 0 {
		t.Fatalf("added cases in ungated files are not findings: %#v", got)
	}
}

func TestGatedProgramTransitiveEnumAdditionIsGated(t *testing.T) {
	base := model(t, map[string]string{
		"enums.x":  "enum Code { OK = 0 }; enum Unused { A = 0 };",
		"shared.x": "struct Wrap { Code code; };",
		"gw.x":     "program Gw { version Gw1 { Wrap get(void) = 1; } = 1; } = 0x20000001;",
	})
	head := model(t, map[string]string{
		"enums.x":  "enum Code { OK = 0, NEW = 1 }; enum Unused { A = 0, B = 1 };",
		"shared.x": "struct Wrap { Code code; };",
		"gw.x":     "program Gw { version Gw1 { Wrap get(void) = 1; } = 1; } = 0x20000001;",
	})
	got := GatedCheck(mustGate(t, "gate gw.x\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R4" || got[0].Subject != "enum Code" || !got[0].Gated || !strings.Contains(got[0].Detail, "reachable from gated program Gw") {
		t.Fatalf("want one gated R4 for reachable enum Code only: %#v", got)
	}
}

func TestGateProgramSeparatesTwoProgramsInOneFile(t *testing.T) {
	base := model(t, map[string]string{
		"indexer.x": `
			program Explorer { version E1 { int get(void) = 1; } = 1; } = 0x4321aaaa;
			program EventIdx { version V1 { int pull(void) = 1; } = 1; } = 0x4321aaac;
		`,
	})
	head := model(t, map[string]string{
		"indexer.x": `
			program Explorer { version E1 { hyper get(void) = 1; } = 1; } = 0x4321aaaa;
			program EventIdx { version V1 { hyper pull(void) = 1; } = 1; } = 0x4321aaac;
		`,
	})
	got := GatedCheck(mustGate(t, "gate program 0x4321aaaa\n"), base, head)
	var gated, advisory int
	for _, f := range got {
		if f.Gated {
			gated++
			if !strings.HasPrefix(f.Subject, "Explorer.") {
				t.Fatalf("unexpected gated finding: %#v", f)
			}
		} else {
			advisory++
		}
	}
	if gated != 1 || advisory != 1 {
		t.Fatalf("want 1 gated and 1 advisory, got %#v", got)
	}
}

func TestVersionLifecycleMaxLiveAndAllowVersions(t *testing.T) {
	base := model(t, map[string]string{
		"gw.x": `program Gw {
			version Gw1 { int f1(void) = 1; } = 1;
			version Gw2 { int f2(void) = 1; } = 2;
		} = 0x20000001;`,
	})
	head := model(t, map[string]string{
		"gw.x": `program Gw {
			version Gw1 { int f1(void) = 1; } = 1;
			version Gw2 { int f2(void) = 1; } = 2;
			version Gw3 { int f3(void) = 1; } = 3;
		} = 0x20000001;`,
	})
	got := GatedCheck(mustGate(t, "gate gw.x\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R9" || !got[0].Gated {
		t.Fatalf("want 1 gated R9 for 3 live versions: %#v", got)
	}
	if got := GatedCheck(mustGate(t, "gate gw.x\nallow-versions 0x20000001 3 # long client migration\n"), base, head); len(got) != 0 {
		t.Fatalf("allow-versions override should permit 3 live versions: %#v", got)
	}
}

func TestRetiredVersionCannotBeReused(t *testing.T) {
	base := model(t, map[string]string{
		"gw.x": `program Gw { version Gw2 { int f2(void) = 1; } = 2; } = 0x20000001;`,
	})
	head := model(t, map[string]string{
		"gw.x": `program Gw {
			version Gw1 { int f1(void) = 1; } = 1;
			version Gw2 { int f2(void) = 1; } = 2;
		} = 0x20000001;`,
	})
	got := GatedCheck(mustGate(t, "gate gw.x\nretired 0x20000001 1 # dropped in v0.2.0\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R10" || !got[0].Gated || !strings.Contains(got[0].Detail, "cannot be reused") {
		t.Fatalf("want gated R10 for reused retired version: %#v", got)
	}
}

func TestReachableEnumCaseRemovalAndRenumberAreGated(t *testing.T) {
	files := func(code string) map[string]string {
		return map[string]string{
			"enums.x": "enum Code { " + code + " }; enum Unused { A = 0, B = 1 };",
			"gw.x":    "program Gw { version Gw1 { Code get(void) = 1; } = 1; } = 0x20000001;",
		}
	}
	base := model(t, files("OK = 0, BAD = 1"))
	for name, code := range map[string]string{"removed": "OK = 0", "renumbered": "OK = 0, BAD = 2"} {
		got := GatedCheck(mustGate(t, "gate program 0x20000001\n"), base, model(t, files(code)))
		if len(got) != 1 || got[0].Rule != "R4" || !got[0].Gated || !strings.Contains(got[0].Detail, "reachable from gated program Gw") {
			t.Fatalf("%s: want one gated R4: %#v", name, got)
		}
	}
	head := model(t, map[string]string{
		"enums.x": "enum Code { OK = 0, BAD = 1 }; enum Unused { A = 0 };",
		"gw.x":    "program Gw { version Gw1 { Code get(void) = 1; } = 1; } = 0x20000001;",
	})
	if got := GatedCheck(mustGate(t, "gate program 0x20000001\n"), base, head); len(got) != 1 || got[0].Gated {
		t.Fatalf("an unreachable enum stays advisory: %#v", got)
	}
}

func TestEnumReachedThroughInlineAggregateIsGated(t *testing.T) {
	files := func(kind string) map[string]string {
		return map[string]string{
			"enums.x":  "enum Kind { " + kind + " };",
			"shared.x": "struct Wrap { union switch (Kind k) { case A: int a; default: void; } body; struct { Kind inner; } nested; };",
			"gw.x":     "program Gw { version Gw1 { Wrap get(void) = 1; } = 1; } = 0x20000001;",
		}
	}
	got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files("A = 0")), model(t, files("A = 0, B = 1")))
	if len(got) != 1 || got[0].Rule != "R4" || got[0].Subject != "enum Kind" || !got[0].Gated {
		t.Fatalf("want one gated R4 for enum Kind: %#v", got)
	}
}

func TestBaseRetirementStaysReserved(t *testing.T) {
	d := gateRepo(t)
	base := commitFile(t, d, "rpc-gate.txt", "gate gw.x\nretired 0x20000001 1 # dropped in v0.2.0\n")
	head := commitFile(t, d, "rpc-gate.txt", "gate gw.x\n")
	g, err := LoadGate(d, base, head)
	if err != nil {
		t.Fatal(err)
	}
	old := model(t, map[string]string{"gw.x": "program Gw { version Gw2 { int f2(void) = 1; } = 2; } = 0x20000001;"})
	cur := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { int f1(void) = 1; } = 1; version Gw2 { int f2(void) = 1; } = 2; } = 0x20000001;"})
	got := GatedCheck(g, old, cur)
	if len(got) != 2 || got[0].Rule != "R10" || !strings.Contains(got[0].Detail, "`retired` line was removed") || got[1].Rule != "R10" || !strings.Contains(got[1].Detail, "cannot be reused") {
		t.Fatalf("want R10 for the dropped line and for the reuse: %#v", got)
	}
}

func TestRetiringVersionZeroDoesNotExcuseDeletingTheProgram(t *testing.T) {
	base := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void ping(void) = 1; } = 1; } = 0x20000001;"})
	head := model(t, map[string]string{"other.x": "struct Unrelated { int a; };"})
	got := GatedCheck(mustGate(t, "gate gw.x\nretired 0x20000001 0 # drained\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R7" || got[0].Version != nil || !got[0].Gated {
		t.Fatalf("want the whole-program R7 to survive: %#v", got)
	}
}

func TestRenumberingOntoAGatedNumberIsGated(t *testing.T) {
	base := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void ping(void) = 1; } = 1; } = 0x20000001;"})
	head := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void ping(void) = 1; } = 1; } = 0x20000009;"})
	got := GatedCheck(mustGate(t, "gate program 0x20000009\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R8" || !got[0].Gated {
		t.Fatalf("want one gated R8: %#v", got)
	}
}

func TestSwappingTheEnumAtAGatedUseSiteIsGated(t *testing.T) {
	base := model(t, map[string]string{
		"enums.x": "enum Outcome { OK = 0, BAD = 1 };",
		"gw.x":    "program Gw { version Gw1 { Outcome get(void) = 1; } = 1; } = 0x20000001;",
	})
	head := model(t, map[string]string{
		"enums.x": "enum Outcome { OK = 0, BAD = 1 }; enum OutcomeV2 { OK2 = 0, BAD2 = 1, WORSE2 = 2 };",
		"gw.x":    "program Gw { version Gw1 { OutcomeV2 get(void) = 1; } = 1; } = 0x20000001;",
	})
	got := GatedCheck(mustGate(t, "gate program 0x20000001\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R4" || !got[0].Gated || !strings.Contains(got[0].Detail, "result: {0,1} -> {0,1,2}") {
		t.Fatalf("want one gated R4 for the use site: %#v", got)
	}
	if got := GatedCheck(mustGate(t, ""), base, head); len(got) != 0 {
		t.Fatalf("an ungated program may swap enums: %#v", got)
	}
}

func TestEnumValuesAreComparedAtEachField(t *testing.T) {
	const narrow, wide = "{0,1}", "{0,1,2}"
	cases := map[string]struct{ base, head, want string }{
		"struct field": {
			"struct Reply { A x; B y; A z; };",
			"struct Reply { A x; B y; B z; };",
			"result.z: " + narrow + " -> " + wide,
		},
		"swapped fields": {
			"struct Reply { A x; B y; };",
			"struct Reply { B x; A y; };",
			"result.y: " + wide + " -> " + narrow,
		},
		"second use of a struct": {
			"struct InA { A v; }; struct InB { B v; }; struct Reply { InA x; InB y; InA z; };",
			"struct InA { A v; }; struct InB { B v; }; struct Reply { InA x; InB y; InB z; };",
			"result.z.v: " + narrow + " -> " + wide,
		},
		"inline arm": {
			"struct Reply { A x; B y; union switch (int k) { case 0: struct { A z; } in; } u; };",
			"struct Reply { A x; B y; union switch (int k) { case 0: struct { B z; } in; } u; };",
			"result.u.in.z: " + narrow + " -> " + wide,
		},
		"reordered arms": {
			"union Reply switch (int k) { case 0: A a; case 1: B b; };",
			"union Reply switch (int k) { case 1: B b; case 0: A a; };",
			"",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			files := func(reply string) map[string]string {
				return map[string]string{
					"shared.x": "enum A { A0 = 0, A1 = 1 }; enum B { B0 = 0, B1 = 1, B2 = 2 }; " + reply,
					"gw.x":     "program Gw { version Gw1 { Reply get(void) = 1; } = 1; } = 0x20000001;",
				}
			}
			got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files(tc.base)), model(t, files(tc.head)))
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("want no finding: %#v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Rule != "R4" || !got[0].Gated || !strings.Contains(got[0].Detail, tc.want) {
				t.Fatalf("want one gated R4 with %q: %#v", tc.want, got)
			}
		})
	}
}

func TestUseSiteAndChangedEnumAreBothReported(t *testing.T) {
	files := func(code, second string) map[string]string {
		return map[string]string{
			"enums.x": "enum Code { " + code + " }; enum A { A0 = 0 }; enum B { B0 = 0, B1 = 1 };",
			"gw.x":    "program Gw { version Gw1 { Code get(void) = 1; " + second + " put(void) = 2; } = 1; } = 0x20000001;",
		}
	}
	got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files("OK = 0", "A")), model(t, files("OK = 0, BAD = 1", "B")))
	if len(got) != 2 || got[0].Subject != "enum Code" || !strings.Contains(got[1].Detail, "result: {0} -> {0,1}") {
		t.Fatalf("want the changed enum and the changed use site: %#v", got)
	}
}

func TestUseSitesOfProgramsSharingANumberAreNotCrossed(t *testing.T) {
	m := model(t, map[string]string{"gw.x": "enum A { A0 = 0 }; enum B { B0 = 0, B1 = 1 };" +
		"program One { version One1 { A get(void) = 1; } = 1; } = 0x20000001;" +
		"program Two { version Two1 { B get(void) = 1; } = 1; } = 0x20000001;"})
	if got := GatedCheck(mustGate(t, "gate gw.x\n"), m, m); len(got) != 0 {
		t.Fatalf("a revision matches itself: %#v", got)
	}
}

func TestEnumValueSpellingIsNotAChange(t *testing.T) {
	files := func(ret string) map[string]string {
		return map[string]string{"gw.x": "program Gw { version Gw1 { " + ret + " get(void) = 1; } = 1; } = 0x20000001;",
			"enums.x": "enum A { A1 = 10 }; enum B { B1 = 0x0a };"}
	}
	if got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files("A")), model(t, files("B"))); len(got) != 0 {
		t.Fatalf("10 and 0x0a are one value: %#v", got)
	}
	same := func(value string) map[string]string {
		return map[string]string{"gw.x": "enum A { A1 = " + value + " }; union U switch (A a) { case A1: int n; };" +
			"program Gw { version Gw1 { U get(void) = 1; } = 1; } = 0x20000001;"}
	}
	if got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, same("10")), model(t, same("0x0a"))); len(got) != 0 {
		t.Fatalf("respelling a case is not a renumbering: %#v", got)
	}
}

func TestEnumCaseAliasesResolve(t *testing.T) {
	files := func(value string) map[string]string {
		return map[string]string{
			"enums.x": "enum Base { BASE_OK = " + value + " }; enum Reply { OK = BASE_OK };",
			"gw.x":    "program Gw { version Gw1 { Reply get(void) = 1; } = 1; } = 0x20000001;",
		}
	}
	got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files("0")), model(t, files("1")))
	if !slices.ContainsFunc(got, func(f Finding) bool { return f.Gated && f.Subject == "enum Reply" }) {
		t.Fatalf("want a gated R4 for the aliased case: %#v", got)
	}
}

func TestUnionLabelSpellingIsNotALayoutChange(t *testing.T) {
	files := func(label string) map[string]string {
		return map[string]string{"gw.x": "enum A { READY = 0x0a }; union U switch (A a) { case " + label + ": int n; };" +
			"program Gw { version Gw1 { U get(void) = 1; } = 1; } = 0x20000001;"}
	}
	if got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files("READY")), model(t, files("0x0a"))); len(got) != 0 {
		t.Fatalf("both labels are 10: %#v", got)
	}
}

func TestImplicitEnumValuesAreErrors(t *testing.T) {
	for _, src := range []string{"enum Code { OK, FAILED };", "struct S { enum { OK, FAILED } code; };"} {
		if err := Parse(src, newModel(), "wire.x"); err == nil || !strings.Contains(err.Error(), "explicit value") {
			t.Fatalf("%s: %v", src, err)
		}
	}
}

func TestRetiringAVersionThatWasNeverIssuedIsGated(t *testing.T) {
	m := model(t, map[string]string{"gw.x": "program Gw { version Gw2 { void a(void) = 1; } = 2; } = 0x20000001;"})
	got := GatedCheck(mustGate(t, "gate gw.x\nretired 0x20000001 3 # typo\n"), m, m)
	if len(got) != 1 || got[0].Rule != "R10" || !got[0].Gated || !strings.Contains(got[0].Detail, "never issued") {
		t.Fatalf("want one gated R10: %#v", got)
	}
	if got := GatedCheck(mustGate(t, "gate gw.x\nretired 0x20000001 1 # gone before the gate\n"), m, m); len(got) != 0 {
		t.Fatalf("an older version may be recorded as retired: %#v", got)
	}
}

func TestCollisionWithAProgramMovedOutOfAGatedFileIsGated(t *testing.T) {
	gw := "program Gw { version Gw1 { void a(void) = 1; } = 1; } = 0x20000001;"
	base := model(t, map[string]string{"gw.x": gw})
	head := model(t, map[string]string{"moved.x": gw, "other.x": strings.ReplaceAll(gw, "Gw", "Other")})
	got := GatedCheck(mustGate(t, "gate gw.x\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R8" || !got[0].Gated {
		t.Fatalf("want one gated R8: %#v", got)
	}
}

func TestInlineMembersResolveToTheirWireLayout(t *testing.T) {
	cases := map[string][3]string{
		"typedef in a struct":  {"struct { BitMap keys; } in;", "typedef unsigned int BitMap;", "typedef unsigned hyper BitMap;"},
		"typedef in a union":   {"union switch (int k) { case 0: BitMap keys; } in;", "typedef unsigned int BitMap;", "typedef unsigned hyper BitMap;"},
		"constant bound":       {"struct { int keys[MAXN]; } in;", "const MAXN = 4;", "const MAXN = 8;"},
		"constant enum value":  {"enum { A = FIRST } in;", "const FIRST = 0;", "const FIRST = 1;"},
		"swapped enum cases":   {"enum { OK = X, FAIL = Y } in;", "const X = 0; const Y = 1;", "const X = 1; const Y = 0;"},
		"enum value of a case": {"union switch (Kind k) { case A: int a; } in;", "enum Kind { A = 0 };", "enum Kind { A = 1 };"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			files := func(decl string) map[string]string {
				return map[string]string{
					"shared.x": decl + " struct Claim { " + tc[0] + " };",
					"gw.x":     "program Gw { version Gw1 { void query(Claim) = 1; } = 1; } = 0x20000001;",
				}
			}
			got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files(tc[1])), model(t, files(tc[2])))
			if !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == "R1" && f.Gated }) {
				t.Fatalf("want a gated R1 for the procedure: %#v", got)
			}
		})
	}
}

func TestMovingAProgramOutOfAGatedFileKeepsItsVersionCap(t *testing.T) {
	versions := "version Gw1 { void a(void) = 1; } = 1; version Gw2 { void a(void) = 1; } = 2;"
	base := model(t, map[string]string{"gw.x": "program Gw { " + versions + " } = 0x20000001;"})
	head := model(t, map[string]string{"moved.x": "program Gw { " + versions + " version Gw3 { void a(void) = 1; } = 3; } = 0x20000001;"})
	got := GatedCheck(mustGate(t, "gate gw.x\n"), base, head)
	if !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == "R9" && f.Gated }) {
		t.Fatalf("want a gated R9: %#v", got)
	}
}

func TestLiveVersionsOfAGatedProgramAreAdjacent(t *testing.T) {
	base := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void a(void) = 1; } = 1; } = 0x20000001;"})
	head := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void a(void) = 1; } = 1; version Gw3 { void a(void) = 1; } = 3; } = 0x20000001;"})
	got := GatedCheck(mustGate(t, "gate gw.x\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R9" || !got[0].Gated || !strings.Contains(got[0].Detail, "not adjacent") {
		t.Fatalf("want one gated R9 for the gap: %#v", got)
	}
}

func TestGatedProgramKeepsAVersionAcrossAChange(t *testing.T) {
	gw := func(versions ...int) *Model {
		var body strings.Builder
		for _, v := range versions {
			fmt.Fprintf(&body, "version Gw%d { void a(void) = 1; } = %d; ", v, v)
		}
		return model(t, map[string]string{"gw.x": "program Gw { " + body.String() + "} = 0x20000001;"})
	}
	retired := "retired 0x20000001 1 # drained\n"
	for name, tc := range map[string]struct {
		gate       string
		base, head *Model
		want       int
	}{
		"replaced in one change":  {"gate gw.x\n" + retired, gw(1), gw(2), 1},
		"gated by number":         {"gate program 0x20000001\n" + retired, gw(1), gw(2), 1},
		"both versions replaced":  {"gate gw.x\n" + retired + "retired 0x20000001 2 # drained\n", gw(1, 2), gw(3, 4), 1},
		"new version added":       {"gate gw.x\n", gw(1), gw(1, 2), 0},
		"old version retired":     {"gate gw.x\n" + retired, gw(1, 2), gw(2), 0},
		"window moved by one":     {"gate gw.x\n" + retired, gw(1, 2), gw(2, 3), 0},
		"program that is ungated": {retired, gw(1), gw(2), 0},
	} {
		t.Run(name, func(t *testing.T) {
			got := GatedCheck(mustGate(t, tc.gate), tc.base, tc.head)
			if len(got) != tc.want {
				t.Fatalf("want %d findings: %#v", tc.want, got)
			}
			if tc.want == 1 && (got[0].Rule != "R9" || !got[0].Gated || !strings.Contains(got[0].Detail, "no version in common")) {
				t.Fatalf("want a gated R9 for the lost overlap: %#v", got)
			}
		})
	}
}

func TestInlineLabelsAndBoundsAreNotTypeReferences(t *testing.T) {
	files := func(limit string) map[string]string {
		return map[string]string{
			"other.x":  "namespace Other { enum LIMIT { " + limit + " }; }",
			"shared.x": "const LIMIT = 4; enum Kind { A = 0 }; struct Wrap { struct { int xs[LIMIT]; } nested; union switch (Kind k) { case A: int a; } body; };",
			"gw.x":     "program Gw { version Gw1 { Wrap get(void) = 1; } = 1; } = 0x20000001;",
		}
	}
	got := GatedCheck(mustGate(t, "gate gw.x\n"), model(t, files("X = 0")), model(t, files("X = 0, Y = 1")))
	if len(got) != 0 {
		t.Fatalf("an enum that only shares a name with a bound stays open: %#v", got)
	}
}

func TestDroppingTheNewestVersionIsGated(t *testing.T) {
	base := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void a(void) = 1; } = 1; version Gw2 { void a(void) = 1; } = 2; } = 0x20000001;"})
	head := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void a(void) = 1; } = 1; } = 0x20000001;"})
	got := GatedCheck(mustGate(t, "gate gw.x\nretired 0x20000001 2 # rolled back\n"), base, head)
	if len(got) != 1 || got[0].Rule != "R9" || !got[0].Gated || !strings.Contains(got[0].Detail, "drops its newest version 2") {
		t.Fatalf("want one gated R9: %#v", got)
	}
}

func TestRetiringAVersionOfAnAddedProgramIsGated(t *testing.T) {
	const other = "program Other { version Other1 { void a(void) = 1; } = 1; } = 0x20000002; "
	const gw = "program Gw { version Gw1 { void a(void) = 1; } = 1; } = 0x20000001;"
	gate := mustGate(t, "gate gw.x\nretired 0x20000001 2 # typo\n")
	base, head := model(t, map[string]string{"gw.x": other}), model(t, map[string]string{"gw.x": other + gw})
	got := GatedCheck(gate, base, head)
	if len(got) != 1 || got[0].Rule != "R10" || !got[0].Gated || !strings.Contains(got[0].Detail, "never issued") {
		t.Fatalf("want one gated R10: %#v", got)
	}
	if got := GatedCheck(gate, base, base); len(got) != 0 {
		t.Fatalf("a program from an excluded file may be retired: %#v", got)
	}
	if got := GatedCheck(gate, newModel(), head); len(got) != 0 {
		t.Fatalf("an empty base says nothing about what was issued: %#v", got)
	}
}

func TestUndeclaredGatedProgramIsReported(t *testing.T) {
	m := model(t, map[string]string{"gw.x": "program Gw { version Gw1 { void a(void) = 1; } = 1; } = 0x20000001;"})
	got := MissingGatedPrograms(mustGate(t, "gate program 0x20000001\ngate program 0x20000002\n"), m, m)
	if !slices.Equal(got, []uint32{0x20000002}) {
		t.Fatalf("want only the undeclared number: %x", got)
	}
}

func TestEnumCaseAliasResolvesInItsOwnScope(t *testing.T) {
	for name, files := range map[string]func(string) map[string]string{
		"anonymous enum in a typedef": func(value string) map[string]string {
			return map[string]string{
				"codes.x": "typedef enum { BASE_OK = " + value + " } Code;",
				"gw.x":    "enum Reply { OK = BASE_OK }; program Gw { version Gw1 { Reply get(void) = 1; } = 1; } = 0x20000001;",
			}
		},
		"constant of the same name elsewhere": func(value string) map[string]string {
			return map[string]string{
				"other.x": "namespace other { const READY = 9; }",
				"gw.x": "namespace gw { enum Base { READY = " + value + " }; enum Reply { OK = READY };" +
					"program Gw { version Gw1 { Reply get(void) = 1; } = 1; } = 0x20000001; }",
			}
		},
		"constant alias declared elsewhere": func(value string) map[string]string {
			return map[string]string{
				"other.x": "const BASE = " + value + "; const ALIAS = BASE;",
				"gw.x": "namespace gw { enum Local { BASE = 9 }; enum Reply { OK = ALIAS };" +
					"program Gw { version Gw1 { Reply get(void) = 1; } = 1; } = 0x20000001; }",
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := GatedCheck(mustGate(t, "gate program 0x20000001\n"), model(t, files("1")), model(t, files("2")))
			if !slices.ContainsFunc(got, func(f Finding) bool { return f.Gated && strings.Contains(f.Subject, "Reply") }) {
				t.Fatalf("want a gated R4 for the aliased case: %#v", got)
			}
		})
	}
}
