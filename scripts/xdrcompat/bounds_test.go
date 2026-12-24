package main

import (
	"strings"
	"testing"
)

func limits(t *testing.T, text string) *WireLimits {
	t.Helper()
	l, err := ParseWireLimits(text)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// uFindings runs the U rules on one wire.x per revision.
func uFindings(t *testing.T, baseSrc, headSrc, baseLimits, headLimits string, enforced bool) []Finding {
	t.Helper()
	base, head := pair(t, baseSrc, headSrc)
	return CheckWireLimits(limits(t, baseLimits), limits(t, headLimits), enforced, base, head)
}

func subjects(fs []Finding, rule string) []string {
	var o []string
	for _, f := range fs {
		if f.Rule == rule {
			o = append(o, f.Subject)
		}
	}
	return o
}

func only(t *testing.T, fs []Finding, rule string, want ...string) {
	t.Helper()
	got := subjects(fs, rule)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%s findings %q, want %q (all: %+v)", rule, got, want, fs)
	}
}

const service = `
const kMax = 16;
const kHuge = 0xffffffff;
typedef opaque Blob<>;
struct Item { opaque bounded<kMax>; opaque huge<kHuge>; Blob blob; };
union Choice switch (int kind) { case 0: Item items<>; case 1: void; default: string note<>; };
program Svc { version Svc1 { Choice svc_call(Item, opaque<>) = 1; } = 1; } = 0x20000001;
`

func TestUnboundedDeclarationsUntrustedInputReaches(t *testing.T) {
	fs := uFindings(t, service, service, "", "", false)
	only(t, fs, "U1",
		"Blob", "Choice.items", "Choice.note", "Item.huge", "Svc.Svc1.svc_call.arg2")
	for _, f := range fs {
		if f.Gated {
			t.Fatalf("advisory until the base has %s: %+v", wireLimitsFile, f)
		}
		if f.Subject == "Item.huge" && !strings.Contains(f.Detail, "procedure svc_call") {
			t.Fatalf("detail says how untrusted input reaches it: %q", f.Detail)
		}
	}
}

func TestBoundedAndUnreachedDeclarationsPass(t *testing.T) {
	src := `
const kMax = 4;
struct Bounded { opaque data<kMax>; string name<64>; int fixed[3]; };
struct Unreached { opaque data<>; };
program Svc { version Svc1 { Bounded svc_call(Bounded) = 1; } = 1; } = 0x20000001;
`
	only(t, uFindings(t, src, src, "", "", true), "U1")
}

func TestATrustedProgramIsNotTheSurface(t *testing.T) {
	trusted := "trusted 0x20000001 # local daemons only\n"
	only(t, uFindings(t, service, service, trusted, trusted, true), "U1")
}

func TestATrustedResultIsNotTheSurface(t *testing.T) {
	src := `
struct Reply { opaque trace<>; Reply *child; };
struct Query { opaque data<>; };
program Svc { version Svc1 { Reply svc_call(Query) = 1; } = 1; } = 0x20000001;
`
	trusted := "trusted Svc.Svc1.svc_call.result # only our own daemon replies\n"

	// Untrusted: the reply's unbounded field, its recursion, and the query.
	fs := uFindings(t, src, src, "", "", true)
	only(t, fs, "U1", "Query.data", "Reply.trace")
	only(t, fs, "U2", "recursive Reply")

	// The result is trusted; the argument still is not.
	fs = uFindings(t, src, src, trusted, trusted, true)
	only(t, fs, "U1", "Query.data")
	only(t, fs, "U2")

	// An argument can be trusted the same way.
	arg := "trusted Svc.Svc1.svc_call.arg1 # only our own daemon calls\n"
	only(t, uFindings(t, src, src, trusted+arg, trusted+arg, true), "U1")

	// Like any exemption, it holds only once the base has it.
	fs = uFindings(t, src, src, "", trusted, true)
	only(t, fs, "U1", "Query.data", "Reply.trace")
	only(t, fs, "U2", "recursive Reply")

	// A type the trusted result shares with an untrusted argument stays on the surface.
	shared := `
struct Blob { opaque data<>; };
program Svc { version Svc1 { Blob svc_call(Blob) = 1; } = 1; } = 0x20000001;
`
	only(t, uFindings(t, shared, shared, trusted, trusted, true), "U1", "Blob.data")
}

func TestAnExemptionHoldsOnlyOnceTheBaseHasIt(t *testing.T) {
	exempt := "unbounded Blob # carries contract code\n"
	all := []string{"Blob", "Choice.items", "Choice.note", "Item.huge", "Svc.Svc1.svc_call.arg2"}

	// In both revisions: Blob is exempt.
	only(t, uFindings(t, service, service, exempt, exempt, true), "U1", all[1:]...)

	// Added by this change: it does not exempt Blob, and says why.
	fs := uFindings(t, service, service, "", exempt, true)
	only(t, fs, "U1", all...)
	for _, f := range fs {
		if !f.Gated {
			t.Fatalf("gated once the base has %s: %+v", wireLimitsFile, f)
		}
		if f.Subject == "Blob" && !strings.Contains(f.Remedy, "needs a change of its own") {
			t.Fatalf("remedy explains the pending exemption: %q", f.Remedy)
		}
	}

	// A trusted line added by this change does not hold either.
	only(t, uFindings(t, service, service, "", "trusted 0x20000001 # local\n", true), "U1", all...)

	// Before the base has the file, the head's file holds (advisory).
	only(t, uFindings(t, service, service, "", exempt, false), "U1", all[1:]...)
}

func TestARecursiveTypeIsFlaggedUntilEveryMemberIsExempt(t *testing.T) {
	src := `
struct Node { int value; Node *next; };
struct Tree { Branch *left; };
struct Branch { Tree *child; };
program Svc { version Svc1 { Node svc_list(Tree) = 1; } = 1; } = 0x20000001;
`
	only(t, uFindings(t, src, src, "", "", false), "U2", "recursive Branch, Tree", "recursive Node")
	partial := "recursive Node # list\nrecursive Tree # tree\n"
	only(t, uFindings(t, src, src, partial, partial, true), "U2", "recursive Branch, Tree")
	full := partial + "recursive Branch # tree\n"
	only(t, uFindings(t, src, src, full, full, true), "U2")
}

func TestMarkedTypesAreTheSurfaceWithoutAProcedure(t *testing.T) {
	src := `
namespace hogd {
// #[rust(untrusted)]
struct Signed { opaque payload<>; };

typedef Signed SignedList<>; // #[rust(untrusted)]
struct NextToTheTypedef { opaque data<>; };

union Message switch (int kind) {
case 0:
  Signed signed; // #[rust(untrusted)]
case 1:
  opaque raw<>;
};

/// A doc comment between the marker and the struct.
// #[rust(untrusted)]
/// More doc.
struct Documented { string name<>; };

struct Plain { opaque data<>; };
}
`
	m := model(t, map[string]string{"wire.x": src})
	if got := strings.Join(sortedKeys(m.Untrusted), " "); got != "hogd.Documented hogd.Message hogd.Signed hogd.SignedList" {
		t.Fatalf("marked %q", got)
	}
	only(t, CheckWireLimits(newWireLimits(), newWireLimits(), false, m, m), "U1",
		"hogd.Documented.name", "hogd.Message.raw", "hogd.Signed.payload", "hogd.SignedList")
}

func TestARootAddsATypeDecodedOutsideAnyProcedure(t *testing.T) {
	src := "namespace hogd { struct Framed { opaque body<>; }; }"
	root := "root hogd.Framed # decoded from stream frames\n"
	only(t, uFindings(t, src, src, "", root, true), "U1", "hogd.Framed.body")
	// A root this change deletes still holds until the deletion lands.
	only(t, uFindings(t, src, src, root, "", true), "U1", "hogd.Framed.body")
}

func TestStaleExemptions(t *testing.T) {
	unbounded := "struct Item { opaque data<>; }; program Svc { version Svc1 { void svc_put(Item) = 1; } = 1; } = 0x20000001;"
	bounded := strings.Replace(unbounded, "<>", "<16>", 1)
	exempt := "unbounded Item.data # contract code\n"

	// This change bounds Item.data but keeps the line: gated.
	fs := uFindings(t, unbounded, bounded, exempt, exempt, true)
	only(t, fs, "U3", "unbounded Item.data")
	if !fs[0].Gated || fs[0].Detail != "this change made the exemption stale" {
		t.Fatalf("%+v", fs[0])
	}
	// Deleting the line in the same change is clean.
	if fs := uFindings(t, unbounded, bounded, exempt, "", true); len(fs) != 0 {
		t.Fatalf("%+v", fs)
	}
	// Stale before this change: reported, not gated.
	fs = uFindings(t, bounded, bounded, exempt, exempt, true)
	only(t, fs, "U3", "unbounded Item.data")
	if fs[0].Gated {
		t.Fatalf("an unrelated change is not blocked: %+v", fs[0])
	}

	// A trusted result whose procedure this change removes: gated. One that
	// never named a procedure, or whose program is trusted, holds nothing.
	result := "trusted Svc.Svc1.svc_put.result # local\n"
	fs = uFindings(t, bounded, "struct Item { opaque data<16>; };", result, result, true)
	only(t, fs, "U3", "trusted Svc.Svc1.svc_put.result")
	if !fs[0].Gated || fs[0].Detail != "this change made the exemption stale" {
		t.Fatalf("%+v", fs[0])
	}
	typo := "trusted Svc.Svc1.svc_get.result # typo\n"
	fs = uFindings(t, bounded, bounded, typo, typo, true)
	only(t, fs, "U3", "trusted Svc.Svc1.svc_get.result")
	if fs[0].Gated {
		t.Fatalf("already stale: %+v", fs[0])
	}
	both := "trusted 0x20000001 # local\n" + result
	only(t, uFindings(t, bounded, bounded, both, both, true), "U3", "trusted Svc.Svc1.svc_put.result")

	// A trusted program this change removes, and a root naming no type.
	gone := "struct Item { opaque data<16>; };"
	lines := "trusted 0x20000001 # local\n"
	fs = uFindings(t, bounded, gone, lines, lines+"root hogd.Missing # typo\n", true)
	only(t, fs, "U3", "trusted 0x20000001", "root hogd.Missing")
	for _, f := range fs {
		if !f.Gated {
			t.Fatalf("%+v", f)
		}
	}
}

func TestInlineAggregatesAreWalked(t *testing.T) {
	src := `
struct Inner { opaque data<>; };
struct Arm { opaque data<>; };
struct Outer {
  struct { Inner inner; string label<>; int count; } nested;
  union switch (int kind) { case 0: Arm arm; case 1: opaque raw<>; default: void; } choice;
};
program Svc { version Svc1 { void svc_put(Outer) = 1; } = 1; } = 0x20000001;
`
	only(t, uFindings(t, src, src, "", "", false), "U1", "Arm.data", "Inner.data", "Outer.choice", "Outer.nested")
}

func TestParseWireLimitsRejects(t *testing.T) {
	for text, want := range map[string]string{
		"unbounded Item.data\n":                                "needs a `# <reason>`",
		"unbounded Item.data #   \n":                           "needs a `# <reason>`",
		"bounded Item.data # x\n":                              "unknown directive",
		"trusted twelve # x\n":                                 "bad program number",
		"trusted Svc.Svc1.svc_call.ret # x\n":                  "bad program number or procedure argument or result",
		"trusted Svc.svc_call.result # x\n":                    "bad program number or procedure argument or result",
		"trusted Svc.Svc1.svc_call.arg0 # x\n":                 "bad program number or procedure argument or result",
		"trusted A.B.c.result # x\ntrusted A.B.c.result # y\n": "duplicate",
		"unbounded a b # x\n":                                  "want `<directive> <name> # <reason>`",
		"root A # x\nroot A # y\n":                             "duplicate",
		"recursive A # x\nrecursive A # x\n":                   "duplicate",
	} {
		if _, err := ParseWireLimits(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: error %v, want %q", text, err, want)
		}
	}
	l := limits(t, "# comment\n\ntrusted 0x7ee79998 # scheduler <-> DB, localhost\nunbounded A.b # why\ntrusted hogd.Svc.Svc1.svc_call.arg2 # ours\n")
	if l.Trusted[0x7ee79998] != "scheduler <-> DB, localhost" || l.Unbounded["A.b"] != "why" || l.TrustedAt["hogd.Svc.Svc1.svc_call.arg2"] != "ours" {
		t.Fatalf("%+v", l)
	}
}

// Inside an inline aggregate only type positions name types: a case label,
// an enum case or a bound constant that shares a type's short name in
// another namespace is not that type.
func TestInlineAggregateLabelsAreNotTypes(t *testing.T) {
	src := `
namespace a {
struct Payload { opaque data<>; };
struct Limit { opaque data<>; };
struct Color { opaque data<>; };
}
namespace b {
const Payload = 1;
const Limit = 8;
struct Holder {
  union switch (int kind) { case Payload: opaque bounded<Limit>; } choice;
  enum { Color = 2 } shade;
};
program Svc { version Svc1 { void svc_put(Holder) = 1; } = 1; } = 0x20000001;
}
`
	only(t, uFindings(t, src, src, "", "", true), "U1")
}

func TestWhatAPeerSendsIsMarkedUntrusted(t *testing.T) {
	src := `
// #[rust(untrusted)]
struct Signed { int body; };
typedef Signed SignedList<4>; // #[rust(untrusted)]
struct Slots { SignedList items; };
struct Bare { int height; };
struct Half { Signed one; // #[rust(untrusted)]
  Bare other; };
union Message switch (int kind) {
case 0:
  Signed signed_one; // #[rust(untrusted)]
case 1:
  Bare bare_one;
default:
  void;
};
program Svc {
  version Old { Bare old_call(Bare) = 1; } = 1;
  version New { Bare new_call(Signed) = 1; Slots slots(void) = 2; void put(Half) = 3; int raw(void) = 4; } = 2;
} = 0x20000001;
`
	peers := "peer Svc.New # validators\npeer Message # gossip\n"
	fs := uFindings(t, src, src, peers, peers, true)
	only(t, fs, "U4", "Message", "Svc.New.new_call.result", "Svc.New.put.arg1", "Svc.New.raw.result")
	for _, f := range fs {
		if !f.Gated {
			t.Fatalf("enforced once the base has %s: %+v", wireLimitsFile, f)
		}
	}
}

func TestAPeerLineNeedsAChangeOfItsOwnToGo(t *testing.T) {
	src := `
struct Bare { int height; };
program Svc { version V { Bare call(void) = 1; } = 1; } = 0x20000001;
`
	only(t, uFindings(t, src, src, "peer Svc.V # validators\n", "", true), "U4", "Svc.V.call.result")
	only(t, uFindings(t, src, src, "", "peer Svc.Gone # validators\n", true), "U3", "peer Svc.Gone")
}
