package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// procDigest returns the digest of the named procedure in a manifest.
func procDigest(t *testing.T, manifest, name string) string {
	t.Helper()
	var d Digests
	if err := json.Unmarshal([]byte(manifest), &d); err != nil {
		t.Fatal(err)
	}
	for _, p := range d.Procedures {
		if p.Name == name {
			return p.Digest
		}
	}
	t.Fatalf("no procedure %s in manifest", name)
	return ""
}

func manifestField(t *testing.T, manifest string, pick func(Digests) string) string {
	t.Helper()
	var d Digests
	if err := json.Unmarshal([]byte(manifest), &d); err != nil {
		t.Fatal(err)
	}
	return pick(d)
}

// The bytes of a listed opaque field are XDR of the inner type, so changing
// the inner type must change every procedure that carries the field, even
// though the field's own shape is still opaque bytes.
func TestPayloadInnerTypeChangesCarryingProcedure(t *testing.T) {
	want := generate(t, digestRepo)
	for _, c := range []struct {
		file, from, to, proc string
	}{
		// sched_submit's TxBatch carries Transactions.
		{"transaction.x", "unsigned hyper nonce", "unsigned int nonce", "sched_submit"},
		// sched_fetch's ItemBatch argument and Fetched result carry SpecItems.
		{"contract_spec.x", "SpecItem *next;", "SpecItem *next;\n  int extra;", "sched_fetch"},
	} {
		got := generate(t, editFile(t, c.file, c.from, c.to))
		if procDigest(t, got, c.proc) == procDigest(t, want, c.proc) {
			t.Errorf("changing the type carried by %s's opaque payload left its digest unchanged", c.proc)
		}
	}
}

func TestRepairSlotEnvelopeShapes(t *testing.T) {
	annotations, err := os.ReadFile(filepath.Join("../..", payloadsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, changed, omit string }{
		{"note", "bristlecone.BristleconeNote", ""},
		{"proposal value", "hogd.ConsensusValue", "bristlecone.BristleconeSafeStatement"},
		{"SAFE value", "hogd.ConsensusValue", "bristlecone.BristleconeProposal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := LoadWorkingTree("../..")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := loadPayloads(m, annotations); err != nil {
				t.Fatal(err)
			}
			// Exercise each path to ConsensusValue independently.
			delete(m.carriers, declRef{kind: kindStruct, key: tc.omit})
			digest := func() string {
				procs, err := procedureDigests(m)
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range procs {
					if p.Name == "repair_missing_slot" {
						return p.Digest
					}
				}
				t.Fatal("repair_missing_slot missing")
				return ""
			}
			before := digest()
			s := m.Structs[tc.changed]
			s.Fields = append(s.Fields, Field{Name: "extra", Type: TypeSpec{Base: "int"}})
			if digest() == before {
				t.Fatalf("changing %s left repair_missing_slot unchanged", tc.changed)
			}
		})
	}
}

// A union arm is listed by its field name like a struct field.
func TestPayloadUnionArmIsCovered(t *testing.T) {
	want := generate(t, digestRepo)
	// Drop only the ItemBatch line, so sched_fetch still reaches SpecItem
	// through the union arm alone.
	repo := editFile(t, payloadsFile, "field hogd.ItemBatch.xdr hogd.SpecItem many\n", "")
	base := generate(t, repo)
	changed := generate(t, copyEdit(t, repo, "contract_spec.x", "SpecItem *next;", "SpecItem *next;\n  int extra;"))
	if procDigest(t, changed, "sched_fetch") == procDigest(t, base, "sched_fetch") {
		t.Fatal("changing the type carried by a union arm left the procedure digest unchanged")
	}
	if procDigest(t, base, "sched_fetch") == procDigest(t, want, "sched_fetch") {
		t.Fatal("dropping the ItemBatch entry left sched_fetch unchanged")
	}
}

func TestCryptographicSchemeSyscallCodes(t *testing.T) {
	annotations, err := os.ReadFile(filepath.Join("../..", payloadsFile))
	if err != nil {
		t.Fatal(err)
	}
	for syscall, arg := range map[string]string{"VerifySignature": "scheme", "ChangePublicKeyRegistration": "key_scheme"} {
		t.Run(syscall, func(t *testing.T) {
			m, err := LoadWorkingTree("../..")
			if err != nil {
				t.Fatal(err)
			}
			// Isolate this argument from other paths to the same enum.
			var entry string
			for _, line := range strings.Split(string(annotations), "\n") {
				if strings.HasPrefix(line, "codes syscall:"+syscall+"."+arg+" ") {
					entry = line
				}
			}
			entries, err := loadPayloads(m, []byte(entry))
			if err != nil {
				t.Fatal(err)
			}
			spec := []byte("syscall_api_version: {major: 1, minor: 0}\nsyscalls:\n  - name: " + syscall + "\n    inputs: [{name: " + arg + ", typename: int32_t}]\n")
			digest := func() string {
				got, err := syscallsDigest(m, spec, entries)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			before := digest()
			m.Enums["hogd.CryptographicScheme"].Cases["MlDsa65"] = "77"
			if digest() == before {
				t.Fatal("renumbering MlDsa65 left the syscalls digest unchanged")
			}
		})
	}
}

// A syscall span listed as carrying a type is covered like an opaque field.
func TestPayloadSpanInnerTypeChangesSyscalls(t *testing.T) {
	want := generate(t, digestRepo)
	got := generate(t, editFile(t, "contract_spec.x", "SpecItem *next;", "SpecItem *next;\n  int extra;"))
	pick := func(d Digests) string { return d.Syscalls }
	if manifestField(t, got, pick) == manifestField(t, want, pick) {
		t.Fatal("changing the type a span argument carries left the syscalls digest unchanged")
	}
}

// One encoded value and a sequence of them are different contracts.
func TestPayloadMultiplicityIsHashed(t *testing.T) {
	want := generate(t, digestRepo)
	got := generate(t, editFile(t, payloadsFile, "hogd.Transaction many", "hogd.Transaction one"))
	if procDigest(t, got, "sched_submit") == procDigest(t, want, "sched_submit") {
		t.Fatal("one versus many left the digest unchanged")
	}
	pick := func(d Digests) string { return d.Syscalls }
	spans := generate(t, editFile(t, payloadsFile, "span mint.token hogd.SpecItem one", "span mint.token hogd.SpecItem many"))
	if manifestField(t, spans, pick) == manifestField(t, want, pick) {
		t.Fatal("one versus many on a span left the syscalls digest unchanged")
	}
}

// Comments, blank lines and spacing in the payload list change nothing.
func TestPayloadListLayoutIsIgnored(t *testing.T) {
	want := generate(t, digestRepo)
	got := generate(t, editFile(t, payloadsFile, "field hogd.Fetched.blob hogd.SpecItem one\n", "\n# note\nfield   hogd.Fetched.blob\thogd.SpecItem   one   \n"))
	if got != want {
		t.Fatal("reformatting the payload list changed the digests")
	}
}

func TestPayloadListRejectsInvalidEntries(t *testing.T) {
	for _, c := range []struct {
		name, from, to, want string
	}{
		{"unknown owner", "field hogd.Fetched.blob", "field hogd.Nope.blob", "hogd.Nope"},
		{"unknown field", "field hogd.Fetched.blob", "field hogd.Fetched.nope", "nope"},
		{"non-opaque field", "field hogd.Fetched.blob", "field hogd.Batch.counts", "counts"},
		{"enum owner", "field hogd.Fetched.blob", "field hogd.SpecKind.blob", "hogd.SpecKind"},
		{"unknown inner type", "hogd.Fetched.blob hogd.SpecItem", "hogd.Fetched.blob hogd.Nope", "hogd.Nope"},
		{"unknown syscall", "span mint.token", "span nope.token", "nope"},
		{"unknown argument", "span mint.token", "span mint.nope", "nope"},
		{"non-span argument", "span mint.token", "span charge.amount", "amount"},
		{"bad multiplicity", "hogd.Fetched.blob hogd.SpecItem one", "hogd.Fetched.blob hogd.SpecItem some", "some"},
		{"missing multiplicity", "hogd.Fetched.blob hogd.SpecItem one", "hogd.Fetched.blob hogd.SpecItem", "field"},
		{"unknown directive", "span mint.token", "spin mint.token", "spin"},
		{"no field part", "field hogd.Fetched.blob", "field Fetched", "Fetched"},
		{"duplicate entry", "span mint.token hogd.SpecItem one", "span mint.token hogd.SpecItem one\nspan mint.token hogd.SpecItem one", "duplicate"},
		{"duplicate field entry", "field hogd.Fetched.blob hogd.SpecItem one", "field hogd.Fetched.blob hogd.SpecItem one\nfield hogd.Fetched.blob hogd.PingReply one", "duplicate"},
		{"struct and typedef both listed", "field hogd.Fetched.blob", "field hogd.Batch.xdr hogd.SpecItem one\nfield hogd.Fetched.blob", "hogd.Batch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, _, errs := runDigestsCmd(t, "--repo", editFile(t, payloadsFile, c.from, c.to))
			if code != 2 || !strings.Contains(errs, c.want) {
				t.Fatalf("exit %d: %s", code, errs)
			}
		})
	}
}

func TestPayloadListIsRequired(t *testing.T) {
	repo := copyDigestRepo(t, nil)
	if err := os.Remove(filepath.Join(repo, payloadsFile)); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, payloadsFile) {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

// A struct reached through a typedef that is not listed carries nothing: the
// entry belongs to the typedef that says what the bytes are.
func TestPayloadTypedefEntryIsScopedToTheTypedef(t *testing.T) {
	m, err := LoadWorkingTree(digestRepo)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(digestRepo, payloadsFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadPayloads(m, src); err != nil {
		t.Fatal(err)
	}
	plain, err := m.declRefShapeChecked(declRef{kindStruct, "hogd.Batch"})
	if err != nil {
		t.Fatal(err)
	}
	if plain != "struct(var<>(unsigned int),var<>(opaque))" {
		t.Fatalf("unlisted struct: %s", plain)
	}
	tx, err := m.declRefShapeChecked(declRef{kindTypedef, "hogd.TxBatch"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tx, "struct(var<>(unsigned int),var<>(opaque)carrying(many,struct(") {
		t.Fatalf("TxBatch: %s", tx)
	}
	items, err := m.declRefShapeChecked(declRef{kindTypedef, "hogd.ItemBatch"})
	if err != nil {
		t.Fatal(err)
	}
	if items == tx {
		t.Fatal("two typedefs carrying different types have one shape")
	}
}

// copyEdit edits one file of an already-copied fixture in place.
func copyEdit(t *testing.T, repo, file, from, to string) string {
	t.Helper()
	p := filepath.Join(repo, file)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), from) {
		t.Fatalf("%s lacks %q", file, from)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(string(b), from, to)), 0o600); err != nil {
		t.Fatal(err)
	}
	return repo
}

// One generic container reached through two typedefs is two specializations.
// Outer's bytes carry Inner, and Inner's carry Record: the chain is finite,
// so Record's shape must appear in Outer's, not a recursive reference.
func TestPayloadSpecializationsAreDistinctFrames(t *testing.T) {
	src := func(record string) *Model {
		m := model(t, map[string]string{"a.x": "namespace n { struct Record { " + record + " }; struct PB { opaque xdr<>; }; typedef PB Outer; typedef PB Inner; typedef PB Self; }"})
		if _, err := loadPayloads(m, []byte("field n.Outer.xdr n.Inner many\nfield n.Inner.xdr n.Record many\nfield n.Self.xdr n.Self one\n")); err != nil {
			t.Fatal(err)
		}
		return m
	}
	shape := func(m *Model, name string) string {
		s, err := m.declRefShapeChecked(declRef{kindTypedef, name})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	got := shape(src("int a;"), "n.Outer")
	want := "struct(var<>(opaque)carrying(many,struct(var<>(opaque)carrying(many,struct(int)))))"
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if shape(src("hyper a;"), "n.Outer") == got {
		t.Fatal("changing the innermost carried type left the outer shape unchanged")
	}
	// A container that carries itself is still a recursive reference.
	if self := shape(src("int a;"), "n.Self"); self != "struct(var<>(opaque)carrying(one,recursive#0))" {
		t.Fatalf("self-carrying container: %s", self)
	}
}

// A bitset typedef is an unsigned int on the wire, but its bits are the values
// of a flag enum, so moving a flag changes what both sides mean by the same
// bytes. The declared flag values are part of every digest that reaches it.
func TestBitsetFlagValuesAreHashed(t *testing.T) {
	want := generate(t, digestRepo)
	got := generate(t, editFile(t, "sched.x", "kCallModeSafe = 2", "kCallModeSafe = 4"))
	if procDigest(t, got, "sched_call") == procDigest(t, want, "sched_call") {
		t.Error("moving a flag left the digest of a procedure that carries the bitset unchanged")
	}
	sys := func(d Digests) string { return d.Syscalls }
	if manifestField(t, got, sys) == manifestField(t, want, sys) {
		t.Error("moving a flag left the syscalls digest unchanged")
	}
	if procDigest(t, got, "sched_ping") != procDigest(t, want, "sched_ping") {
		t.Error("moving a flag changed a procedure that does not reach the bitset")
	}
	// Flag names are not hashed.
	if renamed := generate(t, editFile(t, "sched.x", "kCallModeFast", "kCallModeQuick")); renamed != want {
		t.Error("renaming a flag changed the digests")
	}
}

func TestBitsetListRejectsInvalidEntries(t *testing.T) {
	const entry = "bitset hogd.CallModeSet hogd.CallMode"
	for _, c := range []struct{ name, to, want string }{
		{"unknown bitset", "bitset hogd.Nope hogd.CallMode", "hogd.Nope"},
		{"unknown flag enum", "bitset hogd.CallModeSet hogd.Nope", "hogd.Nope"},
		{"bitset is not a typedef", "bitset hogd.PingReply hogd.CallMode", "hogd.PingReply"},
		{"bitset is not an integer", "bitset hogd.TxBatch hogd.CallMode", "hogd.TxBatch"},
		{"flag enum is not an enum", "bitset hogd.CallModeSet hogd.PingReply", "hogd.PingReply"},
		{"duplicate entry", entry + "\n" + entry, "duplicate"},
		{"missing flag enum", "bitset hogd.CallModeSet", "bitset"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, _, errs := runDigestsCmd(t, "--repo", editFile(t, payloadsFile, entry, c.to))
			if code != 2 || !strings.Contains(errs, c.want) {
				t.Fatalf("exit %d: %s", code, errs)
			}
		})
	}
}

// An integer field that holds a case of an enum is only an int on the wire,
// so its shape cannot show which value means which code. The declared enums'
// values are part of every digest that reaches the field: renumbering a code,
// or adding one the receiver has never seen, changes it.
func TestCodesEnumValuesAreHashed(t *testing.T) {
	want := generate(t, digestRepo)
	for _, c := range []struct{ name, from, to string }{
		{"renumbered code", "kFailExpired = 3", "kFailExpired = 4"},
		{"added code", "kFailExpired = 3", "kFailExpired = 3, kFailOther = 5"},
		{"second enum renumbered", "kExecRejected = 2", "kExecRejected = 7"},
	} {
		got := generate(t, editFile(t, "sched.x", c.from, c.to))
		if procDigest(t, got, "sched_outcome") == procDigest(t, want, "sched_outcome") {
			t.Errorf("%s: the digest of the procedure that returns the code is unchanged", c.name)
		}
		if procDigest(t, got, "sched_ping") != procDigest(t, want, "sched_ping") {
			t.Errorf("%s: a procedure that does not reach the field changed", c.name)
		}
	}
	// Code names are not hashed, and neither is the order the enums are listed in.
	if renamed := generate(t, editFile(t, "sched.x", "kFailCapacity", "kFailFull")); renamed != want {
		t.Error("renaming a code changed the digests")
	}
	const entry = "codes hogd.Outcome.error_code hogd.FailCode hogd.ExecCode"
	if swapped := generate(t, editFile(t, payloadsFile, entry, "codes hogd.Outcome.error_code hogd.ExecCode hogd.FailCode")); swapped != want {
		t.Error("listing the enums in another order changed the digests")
	}
	// Without the entry the field is a bare int and the codes are not covered.
	if bare := generate(t, editFile(t, payloadsFile, entry, "")); procDigest(t, bare, "sched_outcome") == procDigest(t, want, "sched_outcome") {
		t.Error("removing the codes entry left the digest unchanged")
	}
}

func TestCodesShape(t *testing.T) {
	m := model(t, map[string]string{"a.x": "namespace n { enum A { X = 3, Y = 1 }; enum B { Z = 0 }; typedef int Code;" +
		" struct S { unsigned int source; Code code; Code history<4>; };" +
		" union U switch (int k) { case 0: unsigned int reason; default: void; }; }"})
	if _, err := loadPayloads(m, []byte("codes n.S.code n.B n.A\ncodes n.S.history n.A\ncodes n.U.reason n.B\n")); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"n.S": "struct(unsigned int,intcodes(enum(0),enum(1,3)),var<4>(int)codes(enum(1,3)))",
		"n.U": "union(int;0=>unsigned intcodes(enum(0)),default=>void)",
	} {
		got, err := m.declShapeChecked(key)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", key, got, want)
		}
	}
}

func TestCodesListRejectsInvalidEntries(t *testing.T) {
	const entry = "codes hogd.Outcome.error_code hogd.FailCode hogd.ExecCode"
	for _, c := range []struct{ name, to, want string }{
		{"unknown owner", "codes hogd.Nope.error_code hogd.FailCode", "hogd.Nope"},
		{"unknown field", "codes hogd.Outcome.nope hogd.FailCode", "nope"},
		{"unknown enum", "codes hogd.Outcome.error_code hogd.Nope", "hogd.Nope"},
		{"not an enum", "codes hogd.Outcome.error_code hogd.PingReply", "hogd.PingReply"},
		{"field is not an integer", "codes hogd.Batch.xdr hogd.FailCode", "not an integer"},
		{"field is an enum already", "codes hogd.SpecItem.kind hogd.FailCode", "not an integer"},
		{"owner is a typedef", "codes hogd.TxBatch.counts hogd.FailCode", "hogd.TxBatch"},
		{"enum listed twice", "codes hogd.Outcome.error_code hogd.FailCode hogd.FailCode", "twice"},
		{"duplicate entry", entry + "\ncodes hogd.Outcome.error_code hogd.FailCode", "duplicate"},
		{"no enum", "codes hogd.Outcome.error_code", "codes"},
		{"no field", "codes hogd.Outcome hogd.FailCode", "must name one struct or union"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, _, errs := runDigestsCmd(t, "--repo", editFile(t, payloadsFile, entry, c.to))
			if code != 2 || !strings.Contains(errs, c.want) {
				t.Fatalf("exit %d: %s", code, errs)
			}
		})
	}
}
