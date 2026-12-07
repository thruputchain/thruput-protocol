package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const digestRepo = "testdata/digests/repo"

// copyDigestRepo copies the fixture into a temp dir, passing each file through
// edit, and returns the dir.
func copyDigestRepo(t *testing.T, edit func(name, content string) string) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(digestRepo)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(digestRepo, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if edit != nil {
			s = edit(e.Name(), s)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

func runDigestsCmd(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runDigests(args, &out, &errb)
	return code, out.String(), errb.String()
}

func generate(t *testing.T, repo string) string {
	t.Helper()
	code, out, errs := runDigestsCmd(t, "--repo", repo)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	return out
}

func TestShapeDigestRustAnnotations(t *testing.T) {
	src, err := os.ReadFile("../../shape_intro.x")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^typedef opaque ShapeDigest\[32\];[^\n]*`).Find(src)
	for _, annotation := range []string{"#[rust(newtype)]", "#[rust(no_debug)]"} {
		if !bytes.Contains(line, []byte(annotation)) {
			t.Errorf("ShapeDigest typedef lacks %s", annotation)
		}
	}
}

func TestDigestsGolden(t *testing.T) {
	got := generate(t, digestRepo)
	want, err := os.ReadFile("testdata/digests/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("digest output differs from testdata/digests/expected.json:\n%s", got)
	}
	if again := generate(t, digestRepo); again != got {
		t.Fatal("output is not deterministic")
	}
}

func TestDigestsStableUnderRename(t *testing.T) {
	want := generate(t, digestRepo)
	renames := strings.NewReplacer(
		"SpecItem", "RenamedItem", "SpecString", "RenamedString", "kSpecKindA", "kOther",
		"SpecKind", "RenamedKind", "kMaxName", "kRenamedLimit", "CallArgs", "Arguments",
		"PingReply", "Pong", "Claim", "Statement", "keyed", "other", "weight", "load",
		"TxBatch", "Submission", "ItemBatch", "Items", "Batch", "Bundle", "Fetched", "Got",
		"blob", "bytes", "xdr", "body", "counts", "sizes",
	)
	repo := copyDigestRepo(t, func(name, s string) string {
		// A rename is made everywhere the name is written, including the
		// payload list, which names types and fields.
		if strings.HasSuffix(name, ".x") || name == payloadsFile {
			return renames.Replace(s)
		}
		return s
	})
	if got := generate(t, repo); got != want {
		t.Fatalf("renaming types changed the digests:\n%s\nwant\n%s", got, want)
	}
}

func TestDigestsRespondToShapeChange(t *testing.T) {
	want := generate(t, digestRepo)
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "transaction.x" {
			return strings.Replace(s, "unsigned hyper nonce", "unsigned int nonce", 1)
		}
		return s
	})
	got := generate(t, repo)
	hex := regexp.MustCompile(`"[0-9a-f]{64}"`)
	if got == want {
		t.Fatal("shape change did not change the digests")
	}
	if g, w := hex.FindAllString(got, -1), hex.FindAllString(want, -1); len(g) != len(w) {
		t.Fatalf("digest count changed: %d vs %d", len(g), len(w))
	}
}

func TestSyscallDigestIgnoresDescriptions(t *testing.T) {
	want := generate(t, digestRepo)
	edited := func(from, to string) string {
		repo := copyDigestRepo(t, func(name, s string) string {
			if name == "syscalls.yaml" {
				if !strings.Contains(s, from) {
					t.Fatalf("fixture lacks %q", from)
				}
				return strings.ReplaceAll(s, from, to)
			}
			return s
		})
		return generate(t, repo)
	}
	for _, c := range [][2]string{
		{"Reads a thing.", "Reads another thing."},
		{"name: get_thing", "name: renamed_thing"},
		{"name: key", "name: renamed_arg"},
		{"since_minor: 0", "since_minor: 1"},
		{"Bad pointer.", "A different description."},
	} {
		if got := edited(c[0], c[1]); got != want {
			t.Fatalf("editing %q changed the digests", c[0])
		}
	}
	syscallsLine := regexp.MustCompile(`"syscalls": "[0-9a-f]{64}"`)
	for _, c := range [][2]string{
		{`typename: "Address"`, `typename: "uint32_t"`},
		{"number: 2", "number: 3"},
		{"read_only: true", "read_only: false"},
		{"returns: false", "returns: true"},
		{"optional: true", "optional: false"},
		{"- name: value\n        span_argument: true", "- name: value\n        typename: \"Address\""},
		{"kSyscallErrorCodeFault", "kSyscallErrorCodeNoSyscall"},
		{"syscall_input_count: 7", "syscall_input_count: 8"},
		{"primitive_type: true", "primitive_type: false"},
	} {
		got := edited(c[0], c[1])
		if syscallLine(syscallsLine, got) == syscallLine(syscallsLine, want) {
			t.Fatalf("editing %q left the syscalls digest unchanged", c[0])
		}
	}
}

func syscallLine(re *regexp.Regexp, s string) string { return re.FindString(s) }

func TestSyscallReturnsDefaultAndNull(t *testing.T) {
	const line = "    returns: false\n"
	omitted := editFile(t, "syscalls.yaml", line, "")
	explicit := editFile(t, "syscalls.yaml", line, "    returns: true\n")
	if generate(t, omitted) != generate(t, explicit) {
		t.Fatal("omitted returns must hash as true")
	}
	null := editFile(t, "syscalls.yaml", line, "    returns: null\n")
	code, _, errs := runDigestsCmd(t, "--repo", null)
	if code != 2 || !strings.Contains(errs, "returns") {
		t.Fatalf("explicit null returns: exit %d: %s", code, errs)
	}
}

func TestSyscallDigestRejectsUnknownErrorCode(t *testing.T) {
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "syscalls.yaml" {
			return strings.ReplaceAll(s, "kSyscallErrorCodeFault", "kSyscallErrorCodeMissing")
		}
		return s
	})
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "kSyscallErrorCodeMissing") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestDigestsErrorOnUnresolvableType(t *testing.T) {
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "sched.x" {
			return strings.Replace(s, "unsigned int seq", "Unknown seq", 1)
		}
		return s
	})
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "Unknown") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestDigestsCheckMode(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "program-digests.json")

	if code, _, _ := runDigestsCmd(t, "--repo", digestRepo, "--out", file); code != 0 {
		t.Fatalf("--out exit %d", code)
	}
	if code, _, errs := runDigestsCmd(t, "--repo", digestRepo, "--check", file); code != 0 {
		t.Fatalf("fresh file: exit %d: %s", code, errs)
	}

	stale, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	stale = []byte(strings.Replace(string(stale), `"syscalls": "`, `"syscalls": "0`, 1))
	if err := os.WriteFile(file, stale, 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runDigestsCmd(t, "--repo", digestRepo, "--check", file)
	if code != 1 || !strings.Contains(errs, "out of date") {
		t.Fatalf("stale file: exit %d: %s", code, errs)
	}

	if code, _, _ := runDigestsCmd(t, "--repo", digestRepo, "--check", filepath.Join(dir, "absent.json")); code != 2 {
		t.Fatalf("missing file: exit %d", code)
	}
	if code, _, _ := runDigestsCmd(t, "--repo", digestRepo, "--check", file, "--out", file); code != 2 {
		t.Fatalf("--check with --out: exit %d", code)
	}
}

func TestLoadWorkingTreeSkipsExcludedAndNested(t *testing.T) {
	repo := copyDigestRepo(t, nil)
	if err := os.WriteFile(filepath.Join(repo, "discovery_deprecated.x"), []byte("struct Dup { int a; };\nstruct Dup { int b; };"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "nested.x"), []byte("struct ??"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadWorkingTree(repo)
	if err != nil {
		t.Fatal(err)
	}
	if m.Programs["hogd.SchedGateway"] == nil {
		t.Fatal("program missing")
	}
}

func TestDigestFixtureShapes(t *testing.T) {
	m, err := LoadWorkingTree(digestRepo)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.declShapeChecked("hogd.Transaction")
	if err != nil {
		t.Fatal(err)
	}
	want := "struct(struct(var<16>(string),enum(0,1),optional(recursive#0))," +
		"union(enum(0,1);0=>struct(fixed[32](opaque),int),1=>void),unsigned hyper)"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// The golden transactionHash must be the hash of exactly the shapes of
	// Transaction and of what its signature and derived hashes are made from,
	// in the documented order.
	all := strings.Join([]string{
		want,
		"struct(int,var<256>(opaque))",    // DomainSeparator
		"fixed[32](opaque)",               // NetworkHash
		"union(int;0=>fixed[32](opaque))", // PublicKey
		"struct(fixed[32](opaque),fixed[32](opaque))", // ContractDeploymentHashPreimage
	}, "\n")
	golden, err := os.ReadFile("testdata/digests/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(golden), `"transactionHash": "`+sha256Hex(all)+`"`) {
		t.Fatal("golden transactionHash is not sha256 of the documented shapes")
	}
}

// The CLI signs cxs(DomainSeparator) || NetworkHash || xdr(Transaction),
// names keys and pubkey accounts by hashes that start with a DomainSeparator,
// and derives a deployed address from ContractDeploymentHashPreimage. None of
// these is reached from Transaction, so each is hashed beside it: a change to
// any of them makes hogd reject, or disagree with, what the CLI computes.
func TestTransactionHashCoversSigningPreimages(t *testing.T) {
	want := generate(t, digestRepo)
	pick := func(d Digests) string { return d.TransactionHash }
	re := regexp.MustCompile(`"transactionHash": "[0-9a-f]{64}"`)
	for _, c := range []struct{ name, from, to string }{
		{"domain separator", "opaque domain_separator<256>;", "opaque domain_separator<256>;\n  int extra;"},
		{"network hash", "typedef opaque NetworkHash[32];", "typedef opaque NetworkHash[64];"},
		{"public key", "opaque ed25519[32];", "opaque ed25519[33];"},
		{"deployment preimage", "opaque contract_hash[32];", "opaque contract_hash[32];\n  opaque network[32];"},
	} {
		got := generate(t, editFile(t, "transaction.x", c.from, c.to))
		if manifestField(t, got, pick) == manifestField(t, want, pick) {
			t.Errorf("%s: a layout change left transactionHash unchanged", c.name)
		}
		if strings.Replace(got, re.FindString(got), re.FindString(want), 1) != want {
			t.Errorf("%s: a digest other than transactionHash changed", c.name)
		}
	}
	// The types are found by name, so losing one fails rather than drops it.
	for _, name := range []string{"DomainSeparator", "NetworkHash", "PublicKey", "ContractDeploymentHashPreimage"} {
		code, _, errs := runDigestsCmd(t, "--repo", editFile(t, "transaction.x", name, name+"Renamed"))
		if code != 2 || !strings.Contains(errs, "hogd."+name) {
			t.Errorf("%s renamed: exit %d: %s", name, code, errs)
		}
	}
}

// editFile returns a copy of the fixture with from replaced by to in file.
func editFile(t *testing.T, file, from, to string) string {
	t.Helper()
	return copyDigestRepo(t, func(name, s string) string {
		if name != file {
			return s
		}
		if !strings.Contains(s, from) {
			t.Fatalf("fixture %s lacks %q", file, from)
		}
		return strings.ReplaceAll(s, from, to)
	})
}

func TestSyscallDigestCoversArgumentLayout(t *testing.T) {
	want := generate(t, digestRepo)
	got := generate(t, editFile(t, "sched.x", "typedef opaque Address[32];", "typedef opaque Address[16];"))
	re := regexp.MustCompile(`"syscalls": "[0-9a-f]{64}"`)
	if syscallLine(re, got) == syscallLine(re, want) {
		t.Fatal("changing the layout of a syscall argument type left the syscalls digest unchanged")
	}
	if strings.Replace(got, syscallLine(re, got), syscallLine(re, want), 1) != want {
		t.Fatal("an argument layout change altered more than the syscalls digest")
	}
}

func TestSyscallDigestStableUnderArgumentTypeRename(t *testing.T) {
	want := generate(t, digestRepo)
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "sched.x" || name == "syscalls.yaml" {
			return strings.ReplaceAll(s, "Address", "Wallet")
		}
		return s
	})
	if got := generate(t, repo); got != want {
		t.Fatalf("renaming a syscall argument type changed the digests:\n%s", got)
	}
}

func TestSyscallDigestRejectsUnresolvedArgumentType(t *testing.T) {
	repo := editFile(t, "syscalls.yaml", `typename: "Address"`, `typename: "NoSuchType"`)
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "NoSuchType") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestDigestsRejectDuplicateProcedure(t *testing.T) {
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "sched.x" {
			return s + "namespace hogd {\nprogram Twin {\n  version TwinV1 {\n    void twin_ping(void) = 0;\n  } = 1;\n} = 0x7ee7aaaa;\n}\n"
		}
		return s
	})
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "duplicate") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestSyscallDigestRejectsUnknownKeys(t *testing.T) {
	for _, c := range [][2]string{
		{"syscall_input_count: 7", "syscall_input_count: 7\nbogus_top: 1"},
		{"number: 2\n", "number: 2\n    bogus_syscall: 1\n"},
		{`typename: "Address"`, "typename: \"Address\"\n        bogus_arg: 1"},
		{"code: kSyscallErrorCodeNone", "code: kSyscallErrorCodeNone\n        bogus_err: 1"},
		{`rust_name: "Address"`, "rust_name: \"Address\"\n    bogus_mapping: 1"},
	} {
		code, _, errs := runDigestsCmd(t, "--repo", editFile(t, "syscalls.yaml", c[0], c[1]))
		if code != 2 || !strings.Contains(errs, "bogus") {
			t.Fatalf("%q: exit %d: %s", c[0], code, errs)
		}
	}
}

func TestSyscallDigestRejectsDuplicateTypeMapping(t *testing.T) {
	repo := editFile(t, "syscalls.yaml", `rust_name: "Address"`, "rust_name: \"Address\"\n  - base_name: \"uint32_t\"\n    rust_name: \"u32\"")
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "uint32_t") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

var syscallsDigestLine = regexp.MustCompile(`"syscalls": "[0-9a-f]{64}"`)

// assertOnlySyscallsChanged fails unless got and want differ in the syscalls
// digest and nowhere else.
func assertOnlySyscallsChanged(t *testing.T, got, want, what string) {
	t.Helper()
	g, w := syscallLine(syscallsDigestLine, got), syscallLine(syscallsDigestLine, want)
	if g == w {
		t.Fatalf("%s left the syscalls digest unchanged", what)
	}
	if strings.Replace(got, g, w, 1) != want {
		t.Fatalf("%s altered more than the syscalls digest", what)
	}
}

// Weight and RuntimeMemoryLength are both unsigned int, but only Weight's
// type mapping is primitive_type, so swapping one for the other moves the
// argument from a register value to a memory offset.
func TestSyscallDigestCoversPassingMode(t *testing.T) {
	want := generate(t, digestRepo)
	got := generate(t, editFile(t, "syscalls.yaml", `typename: "Weight"`, `typename: "RuntimeMemoryLength"`))
	assertOnlySyscallsChanged(t, got, want, "replacing a by-value input with a by-reference one of the same layout")
}

// An optional argument is passed as a pointer even when its type is primitive.
func TestSyscallDigestPassingModeOfOptional(t *testing.T) {
	m, err := LoadWorkingTree(digestRepo)
	if err != nil {
		t.Fatal(err)
	}
	prim := map[string]bool{"uint32_t": true}
	for _, c := range []struct {
		arg   syscallArg
		input bool
		want  string
	}{
		{syscallArg{Typename: "uint32_t"}, true, "value"},
		{syscallArg{Typename: "uint32_t", Optional: true}, true, "reference"},
		{syscallArg{Typename: "uint32_t"}, false, "reference"},
		{syscallArg{Typename: "Address"}, true, "reference"},
		{syscallArg{SpanArgument: true}, true, "span"},
	} {
		got, err := canonicalArgs(m, []syscallArg{c.arg}, c.input, prim, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got[0].Mode != c.want {
			t.Fatalf("%+v input=%v: mode %q want %q", c.arg, c.input, got[0].Mode, c.want)
		}
	}
}

// Success, Fault and NoSyscall appear in no per-syscall errors list, so a
// swap of their values must still change the digest.
func TestSyscallDigestCoversImplicitResultCodes(t *testing.T) {
	want := generate(t, digestRepo)
	swapped := editFile(t, "syscall_error.x", "kSyscallErrorCodeNone = 0,\n  kSyscallErrorCodeFault = 1,", "kSyscallErrorCodeNone = 1,\n  kSyscallErrorCodeFault = 0,")
	assertOnlySyscallsChanged(t, generate(t, swapped), want, "swapping None and Fault")
	moved := editFile(t, "syscall_error.x", "kSyscallErrorCodeInvalidSyscallInput = 7", "kSyscallErrorCodeInvalidSyscallInput = 8")
	assertOnlySyscallsChanged(t, generate(t, moved), want, "renumbering InvalidSyscallInput")
}

func TestSyscallDigestRejectsMissingImplicitResultCode(t *testing.T) {
	for _, name := range []string{"kSyscallErrorCodeNoSyscall", "kSyscallErrorCodeInvalidSyscallInput"} {
		repo := editFile(t, "syscall_error.x", name, "kSyscallErrorCodeRenamed")
		code, _, errs := runDigestsCmd(t, "--repo", repo)
		if code != 2 || !strings.Contains(errs, name) {
			t.Fatalf("%s: exit %d: %s", name, code, errs)
		}
	}
}

// Program numbers are uint32 on the wire and in the manifest, whatever the
// width of int on the build.
func TestDigestsProgramNumbersAreUint32(t *testing.T) {
	var _ uint32 = ProcedureDigest{}.Program
	var _ uint32 = Program{}.Number
	out := generate(t, digestRepo)
	high := strings.Index(out, `"program": 2326297254,`)
	low := strings.Index(out, `"program": 2129111722,`)
	if high < 0 || low < 0 || high < low {
		t.Fatalf("0x8aa87aa6 must render as 2326297254 and sort after 0x7ee7aaaa:\n%s", out)
	}
	for _, n := range []string{"0x100000000", "-1"} {
		m := newModel()
		if err := Parse("program P { version V { void p(void) = 0; } = 1; } = "+n+";", m, "a.x"); err == nil {
			t.Fatalf("program number %s was accepted", n)
		}
	}
}

// The host admits an artifact by syscall_api_version, so a version bump that
// leaves every layout alone must still change the syscalls digest.
func TestSyscallDigestCoversAPIVersion(t *testing.T) {
	want := generate(t, digestRepo)
	for _, c := range [][2]string{{"major: 1", "major: 2"}, {"minor: 3", "minor: 0"}} {
		assertOnlySyscallsChanged(t, generate(t, editFile(t, "syscalls.yaml", c[0], c[1])), want, "editing "+c[0])
	}
	repo := editFile(t, "syscalls.yaml", "syscall_api_version:\n  major: 1\n  minor: 3\n", "")
	if code, _, errs := runDigestsCmd(t, "--repo", repo); code != 2 || !strings.Contains(errs, "syscall_api_version") {
		t.Fatalf("missing syscall_api_version: exit %d: %s", code, errs)
	}
}

// `unsigned` and `unsigned int` declare one type, as do uint32_t and an XDR
// unsigned int passed the same way.
func TestSyscallDigestCanonicalScalars(t *testing.T) {
	want := generate(t, digestRepo)
	if got := generate(t, editFile(t, "sched.x", "typedef unsigned int Weight;", "typedef unsigned Weight;")); got != want {
		t.Fatalf("respelling unsigned int changed the digests:\n%s", got)
	}
}

func TestDigestsRenderRPCNumbersAsUint32(t *testing.T) {
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "aaa.x" {
			return s + "program Octal { version OctalV1 { void octal_ping(void) = 0x80000000; } = 010; } = 0x20000003;\n"
		}
		return s
	})
	out := generate(t, repo)
	if !strings.Contains(out, "\"version\": 8,\n      \"procedure\": 2147483648,") {
		t.Fatalf("version 010 / procedure 0x80000000 not rendered as 8 / 2147483648:\n%s", out)
	}
}

// hogd's generated syscall code names argument types inside namespace hogd,
// so a root declaration of the same name must not capture them.
func TestSyscallArgumentTypesResolveInHostNamespace(t *testing.T) {
	want := generate(t, digestRepo)
	repo := copyDigestRepo(t, nil)
	if err := os.WriteFile(filepath.Join(repo, "zzz.x"), []byte("typedef unsigned hyper Weight;\ntypedef opaque Address[8];\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := generate(t, repo); got != want {
		t.Fatalf("a root type named like a hogd argument type changed the digests:\n%s", got)
	}
}

// A missing typename is valid only on a span; hogd cannot generate any other
// argument without one.
func TestSyscallDigestRejectsUntypedNonSpan(t *testing.T) {
	repo := editFile(t, "syscalls.yaml", "      - name: amount\n        typename: \"Weight\"\n", "      - name: amount\n")
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "typename") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

// The contract-spec digest admits a spec only if its reader can reach it: the
// CLI decodes the artifact's extension list and the spec extension wrapper
// before it reads the spec, so a change to either wrapper alone must change
// the digest.
func TestContractSpecDigestCoversArtifactWrapper(t *testing.T) {
	want := generate(t, digestRepo)
	pick := func(d Digests) string { return d.ContractSpec }
	for _, c := range []struct{ what, from, to string }{
		{"a field added to the spec extension", "unsigned int schema_version;", "unsigned int schema_version;\n  unsigned int flags;"},
		{"the extension kind's width", "unsigned int kind;", "unsigned hyper kind;"},
		{"the extension list's framing", "Rv32ArtifactExtension Rv32ArtifactExtensions<>", "Rv32ArtifactExtension Rv32ArtifactExtensions[2]"},
		{"the spec extension's kind value", "kRv32ExtensionContractSpec = 1", "kRv32ExtensionContractSpec = 2"},
	} {
		got := generate(t, editFile(t, "contract.x", c.from, c.to))
		if manifestField(t, got, pick) == manifestField(t, want, pick) {
			t.Errorf("%s left the contractSpec digest unchanged", c.what)
		}
	}
	// The wrapper's spec field carries the spec, so dropping that entry
	// changes the digest too.
	got := generate(t, editFile(t, payloadsFile, "field hogd.Rv32ContractSpecExtension.spec hogd.SpecItem one\n", ""))
	if manifestField(t, got, pick) == manifestField(t, want, pick) {
		t.Error("dropping the spec extension's payload entry left the contractSpec digest unchanged")
	}
}

// The wrapper types are found by name, so renaming one fails generation
// rather than silently dropping it from the digest.
func TestContractSpecDigestRequiresArtifactWrapper(t *testing.T) {
	for _, name := range []string{"Rv32ArtifactExtensionKind {", "Rv32ArtifactExtensions<>", "Rv32ContractSpecExtension {"} {
		renamed := strings.Replace(name, "Rv32", "Rv64", 1)
		code, _, errs := runDigestsCmd(t, "--repo", editFile(t, "contract.x", name, renamed))
		if code != 2 || !strings.Contains(errs, "Rv32") {
			t.Fatalf("%s: exit %d: %s", name, code, errs)
		}
	}
}

// The command takes no positional arguments. Go's flag parser stops at the
// first one, so a stray path before --check would otherwise skip the check.
func TestDigestsRejectPositionalArguments(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.json")
	for _, args := range [][]string{
		{"--repo", digestRepo, "extra"},
		{digestRepo, "--check", missing},
	} {
		code, out, errs := runDigestsCmd(t, args...)
		if code != 2 || out != "" {
			t.Fatalf("%q: exit %d, stdout %d bytes: %s", args, code, len(out), errs)
		}
	}
}

// The CLI admits an embedded spec only at the schema version it reads, so the
// supported version is part of the contract-spec digest even when no layout
// moves.
func TestContractSpecDigestCoversSchemaVersion(t *testing.T) {
	want := generate(t, digestRepo)
	pick := func(d Digests) string { return d.ContractSpec }
	got := generate(t, editFile(t, "contract.x", "kRv32ContractSpecSchemaVersion = 2;", "kRv32ContractSpecSchemaVersion = 3;"))
	if manifestField(t, got, pick) == manifestField(t, want, pick) {
		t.Error("a schema version change alone left the contractSpec digest unchanged")
	}
	for _, other := range []func(Digests) string{
		func(d Digests) string { return d.Syscalls },
		func(d Digests) string { return d.TransactionHash },
	} {
		if manifestField(t, got, other) != manifestField(t, want, other) {
			t.Error("a schema version change moved a digest other than contractSpec")
		}
	}
	// The value counts, not its spelling.
	if got := generate(t, editFile(t, "contract.x", "kRv32ContractSpecSchemaVersion = 2;", "kRv32ContractSpecSchemaVersion = 0x2;")); got != want {
		t.Error("respelling the schema version changed the digests")
	}
	code, _, errs := runDigestsCmd(t, "--repo", editFile(t, "contract.x", "const kRv32ContractSpecSchemaVersion = 2;\n", ""))
	if code != 2 || !strings.Contains(errs, "kRv32ContractSpecSchemaVersion") {
		t.Fatalf("missing schema version: exit %d: %s", code, errs)
	}
}

// Only the spec extension's kind value matters to a reader of the spec: a
// new sibling kind changes nothing it decodes, while moving the spec kind
// does.
func TestContractSpecDigestHashesOnlyTheSpecKind(t *testing.T) {
	want := generate(t, digestRepo)
	pick := func(d Digests) string { return d.ContractSpec }
	sibling := generate(t, editFile(t, "contract.x", "kRv32ExtensionContractSpec = 1 }", "kRv32ExtensionContractSpec = 1, kRv32ExtensionOther = 2 }"))
	if manifestField(t, sibling, pick) != manifestField(t, want, pick) {
		t.Error("adding a sibling extension kind changed the contractSpec digest")
	}
	moved := generate(t, editFile(t, "contract.x", "kRv32ExtensionContractSpec = 1", "kRv32ExtensionContractSpec = 3"))
	if manifestField(t, moved, pick) == manifestField(t, want, pick) {
		t.Error("changing the spec kind's value left the contractSpec digest unchanged")
	}
	code, _, errs := runDigestsCmd(t, "--repo", editFile(t, "contract.x", "kRv32ExtensionContractSpec = 1", "kRv32ExtensionSpec = 1"))
	if code != 2 || !strings.Contains(errs, "kRv32ExtensionContractSpec") {
		t.Fatalf("missing spec kind: exit %d: %s", code, errs)
	}
}

// An empty path is not an absent flag: `--check ""` must not pass by
// checking nothing, and `--out ""` must not print instead of writing.
func TestDigestsRejectEmptyPaths(t *testing.T) {
	for _, args := range [][]string{
		{"--repo", digestRepo, "--check", ""},
		{"--repo", digestRepo, "--check="},
		{"--repo", digestRepo, "--out", ""},
		{"--repo", digestRepo, "--out="},
	} {
		code, out, errs := runDigestsCmd(t, args...)
		if code != 2 || out != "" {
			t.Fatalf("%q: exit %d, stdout %d bytes: %s", args, code, len(out), errs)
		}
	}
}

// yaml.Decoder reads one document per Decode, so a second document in
// syscalls.yaml would be left out of the digest without an error.
func TestSyscallDigestRejectsSecondDocument(t *testing.T) {
	repo := copyDigestRepo(t, func(name, s string) string {
		if name == "syscalls.yaml" {
			return s + "\n---\nsyscall_input_count: 9\n"
		}
		return s
	})
	code, _, errs := runDigestsCmd(t, "--repo", repo)
	if code != 2 || !strings.Contains(errs, "more than one document") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}
