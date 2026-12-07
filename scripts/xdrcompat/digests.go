package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// digestFormat names the file's schema. A change to how any digest is
// computed is a new format, because consumers compare digests across
// protocol commits and a silent change would read as every shape differing.
const digestFormat = "thruput-program-digests-v1"

// ProcedureDigest is the shape digest of one RPC procedure. Program, version
// and procedure are the wire identity; the names are for people reading the
// file and are not part of any digest.
type ProcedureDigest struct {
	Program     uint32 `json:"program"`
	Version     uint32 `json:"version"`
	Procedure   uint32 `json:"procedure"`
	ProgramName string `json:"programName"`
	Name        string `json:"name"`
	Digest      string `json:"digest"`
}

// Digests is the content of program-digests.json.
type Digests struct {
	Format          string            `json:"format"`
	Procedures      []ProcedureDigest `json:"procedures"`
	Syscalls        string            `json:"syscalls"`
	ContractSpec    string            `json:"contractSpec"`
	TransactionHash string            `json:"transactionHash"`
}

const (
	syscallErrorEnum = "hogd.SyscallErrorCode"
	contractSpecFile = "contract_spec.x"
)

// transactionHashTypes are the types the bundled CLI hashes or signs outside
// any procedure call, in hashing order. Transaction is hashed for the
// transaction hash and signed, and it contains the Contract hashed for a
// contract hash and the PubkeyAccountPreimage hashed for an account address.
// The rest are not reached from it: the signature preimage is
// cxs(DomainSeparator) || NetworkHash || xdr(Transaction); a key is named by
// sha256(cxs(DomainSeparator) || cxs(PublicKey)); and a deployed address is
// sha256(xdr(ContractDeploymentHashPreimage)). Each is found by name, so
// renaming one fails generation instead of dropping it from the digest.
var transactionHashTypes = []string{
	"hogd.Transaction",
	"hogd.DomainSeparator",
	"hogd.NetworkHash",
	"hogd.PublicKey",
	"hogd.ContractDeploymentHashPreimage",
}

// LoadWorkingTree parses the production interface set from the files on disk:
// .x files at the top of repo, less excludedFiles. It is LoadRevision for a
// checkout rather than a git revision.
func LoadWorkingTree(repo string) (*Model, error) {
	entries, err := os.ReadDir(repo)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, ".x") && !excludedFiles[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	m := newModel()
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(repo, n))
		if err != nil {
			return nil, err
		}
		if err := Parse(string(b), m, n); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func sha256Hex(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

// ComputeDigests derives every digest from the model, the syscall spec and
// the opaque payload list.
func ComputeDigests(m *Model, syscallsYAML, payloads []byte) (*Digests, error) {
	arguments, err := loadPayloads(m, payloads)
	if err != nil {
		return nil, err
	}
	procs, err := procedureDigests(m)
	if err != nil {
		return nil, err
	}
	sys, err := syscallsDigest(m, syscallsYAML, arguments)
	if err != nil {
		return nil, err
	}
	spec, err := contractSpecDigest(m)
	if err != nil {
		return nil, err
	}
	tx, err := transactionHashDigest(m)
	if err != nil {
		return nil, err
	}
	return &Digests{
		Format: digestFormat, Procedures: procs, Syscalls: sys,
		ContractSpec: spec, TransactionHash: tx,
	}, nil
}

// transactionHashDigest hashes the shapes of transactionHashTypes, joined by
// a newline in that order.
func transactionHashDigest(m *Model) (string, error) {
	shapes := make([]string, len(transactionHashTypes))
	for i, key := range transactionHashTypes {
		c := m.declsNamed(key)
		if len(c) != 1 {
			return "", fmt.Errorf("%s names %d declarations, want 1; the transaction-hash digest covers it", key, len(c))
		}
		s, err := m.declRefShapeChecked(c[0])
		if err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		shapes[i] = s
	}
	return sha256Hex(strings.Join(shapes, "\n")), nil
}

type wireKey struct {
	program, version, procedure uint32
}

func procedureDigests(m *Model) ([]ProcedureDigest, error) {
	out := []ProcedureDigest{}
	seen := map[wireKey]string{}
	for _, key := range sortedKeys(m.Programs) {
		prog := m.Programs[key]
		for vn, ver := range prog.Versions {
			for pn, p := range ver.Procs {
				args, ret, err := m.procShapeChecked(p, ver.Namespace)
				if err != nil {
					return nil, fmt.Errorf("%s v%d %s: %w", key, vn, p.Name, err)
				}
				wk := wireKey{prog.Number, vn, pn}
				if first, dup := seen[wk]; dup {
					return nil, fmt.Errorf("duplicate procedure %#x v%d #%d: %s and %s", prog.Number, vn, pn, first, key+"."+p.Name)
				}
				seen[wk] = key + "." + p.Name
				out = append(out, ProcedureDigest{
					Program: prog.Number, Version: vn, Procedure: pn,
					ProgramName: prog.Name, Name: p.Name,
					Digest: sha256Hex(args, ret),
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Program != b.Program {
			return a.Program < b.Program
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return a.Procedure < b.Procedure
	})
	return out, nil
}

// contractSpecDigest hashes the shapes of every type declared in
// contract_spec.x, sorted so that reordering declarations changes nothing.
// Each declaration is hashed as itself, even where another file declares a
// type of the same qualified name.
func contractSpecDigest(m *Model) (string, error) {
	var refs []declRef
	add := func(kind declKind, k, file string) {
		if file == contractSpecFile {
			refs = append(refs, declRef{kind, k})
		}
	}
	for k, d := range m.Structs {
		add(kindStruct, k, d.Origin.Path)
	}
	for k, d := range m.Enums {
		add(kindEnum, k, d.Origin.Path)
	}
	for k, d := range m.Unions {
		add(kindUnion, k, d.Origin.Path)
	}
	for k, d := range m.Typedefs {
		add(kindTypedef, k, d.Origin.Path)
	}
	if len(refs) == 0 {
		return "", fmt.Errorf("no types are declared in %s", contractSpecFile)
	}
	shapes := make([]string, len(refs))
	for i, r := range refs {
		s, err := m.declRefShapeChecked(r)
		if err != nil {
			return "", fmt.Errorf("%s: %w", r.key, err)
		}
		shapes[i] = s
	}
	sort.Strings(shapes)
	wrapper, err := artifactSpecWrapper(m)
	if err != nil {
		return "", err
	}
	return sha256Hex(strings.Join(shapes, "\n"), strings.Join(wrapper, "\n")), nil
}

// The contract.x names a reader of an RV32 artifact goes through to reach the
// spec. They are found by name, so renaming one fails generation instead of
// dropping it from the digest.
const (
	// The extension kinds; only the spec's kind value is hashed, so a new
	// sibling kind changes nothing a spec reader decodes.
	extensionKindEnum = "hogd.Rv32ArtifactExtensionKind"
	specExtensionKind = "kRv32ExtensionContractSpec"
	// The extension list that ends the artifact, and the spec extension's
	// body, whose `spec` field the payload list says carries the spec.
	extensionListType = "hogd.Rv32ArtifactExtensions"
	specExtensionType = "hogd.Rv32ContractSpecExtension"
	// The one schema_version a reader accepts: a new schema with the same
	// layout still changes what the reader admits.
	specSchemaVersion = "hogd.kRv32ContractSpecSchemaVersion"
)

// artifactSpecWrapper renders, in hashing order, the spec extension's kind
// value, the shapes of the extension list and of the spec extension, and the
// accepted spec schema version.
func artifactSpecWrapper(m *Model) ([]string, error) {
	one := func(key string, kind declKind) (declRef, error) {
		c := m.declsNamed(key)
		if len(c) != 1 || c[0].kind != kind {
			return declRef{}, fmt.Errorf("%s must be one %s declaration; the contract-spec digest covers it", key, kind)
		}
		return c[0], nil
	}
	kinds, err := one(extensionKindEnum, kindEnum)
	if err != nil {
		return nil, err
	}
	enum := m.Enums[kinds.key]
	raw, ok := enum.Cases[specExtensionKind]
	if !ok {
		return nil, fmt.Errorf("%s has no case %s, which the contract-spec digest needs", extensionKindEnum, specExtensionKind)
	}
	kind, err := m.digestIntChecked(enum.Namespace, raw)
	if err != nil {
		return nil, fmt.Errorf("%s.%s: %w", extensionKindEnum, specExtensionKind, err)
	}
	out := []string{"kind=" + strconv.FormatInt(kind, 10)}
	for _, w := range []struct {
		key  string
		kind declKind
	}{{extensionListType, kindTypedef}, {specExtensionType, kindStruct}} {
		r, err := one(w.key, w.kind)
		if err != nil {
			return nil, err
		}
		s, err := m.declRefShapeChecked(r)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", w.key, err)
		}
		out = append(out, s)
	}
	c := m.Constants[specSchemaVersion]
	if c == nil {
		return nil, fmt.Errorf("constant %s is not declared; the contract-spec digest covers it", specSchemaVersion)
	}
	v, err := m.digestIntChecked(c.Namespace, c.Value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", specSchemaVersion, err)
	}
	return append(out, "schemaVersion="+strconv.FormatInt(v, 10)), nil
}

// The syscall digest hashes a canonical JSON encoding of the ABI-visible parts
// of syscalls.yaml. The structs list every key the file may carry, including
// the ones excluded from the digest, so that decoding with KnownFields fails
// on a new key instead of silently leaving it out of the digest.
//
// syscall_api_version is covered: the host admits an RV32 artifact by it, so a
// version bump that changes no layout still changes what the host accepts.
// Excluded as not ABI: every name and description, since_minor, experimental,
// dot_zero_type and rust_name.
type syscallYAML struct {
	APIVersion   *apiVersion   `yaml:"syscall_api_version"`
	InputCount   int           `yaml:"syscall_input_count"`
	TypeMappings []typeMapping `yaml:"type_mappings"`
	Syscalls     []struct {
		Name         string       `yaml:"name"`
		Description  string       `yaml:"description"`
		Number       int          `yaml:"number"`
		SinceMinor   int          `yaml:"since_minor"`
		Experimental bool         `yaml:"experimental"`
		DotZeroType  bool         `yaml:"dot_zero_type"`
		Inputs       []syscallArg `yaml:"inputs"`
		Outputs      []syscallArg `yaml:"outputs"`
		Returns      yaml.Node    `yaml:"returns"`
		ReadOnly     bool         `yaml:"read_only"`
		Errors       []struct {
			Code        string `yaml:"code"`
			Description string `yaml:"description"`
		} `yaml:"errors"`
	} `yaml:"syscalls"`
}

type apiVersion struct {
	Major int `yaml:"major" json:"major"`
	Minor int `yaml:"minor" json:"minor"`
}

type typeMapping struct {
	BaseName      string `yaml:"base_name"`
	RustName      string `yaml:"rust_name"`
	DotZeroType   bool   `yaml:"dot_zero_type"`
	PrimitiveType bool   `yaml:"primitive_type"`
}

type syscallArg struct {
	Name         string `yaml:"name"`
	Description  string `yaml:"description"`
	Typename     string `yaml:"typename"`
	SpanArgument bool   `yaml:"span_argument"`
	Optional     bool   `yaml:"optional"`
}

// canonicalArg carries the layout of an argument's type, never its name, and
// how the argument crosses the syscall boundary.
type canonicalArg struct {
	Shape        string `json:"shape"`
	SpanArgument bool   `json:"spanArgument"`
	Optional     bool   `json:"optional"`
	Mode         string `json:"mode"`
}

// Passing modes, as hogd's syscall_spec/gen_syscalls.py decides them: an
// input whose typename has a primitive_type type mapping and is not optional
// is one register value; a span is a pointer and length; anything else is an
// offset into contract memory.
const (
	passByValue     = "value"
	passByReference = "reference"
	passSpan        = "span"
)

// implicitErrors are the SyscallErrorCode values every syscall can return
// without listing them in its errors: success, a bad pointer, an unsupported
// number, and a non-read-only syscall called from a read-only frame. Each is
// found by its case name, so renaming one fails generation.
type implicitErrors struct {
	Success       int64 `json:"success"`
	Fault         int64 `json:"fault"`
	NoSyscall     int64 `json:"noSyscall"`
	ReadOnlyFrame int64 `json:"readOnlyFrame"`
}

var implicitErrorNames = []struct {
	name string
	set  func(*implicitErrors, int64)
}{
	{"kSyscallErrorCodeNone", func(e *implicitErrors, v int64) { e.Success = v }},
	{"kSyscallErrorCodeFault", func(e *implicitErrors, v int64) { e.Fault = v }},
	{"kSyscallErrorCodeNoSyscall", func(e *implicitErrors, v int64) { e.NoSyscall = v }},
	{"kSyscallErrorCodeInvalidSyscallInput", func(e *implicitErrors, v int64) { e.ReadOnlyFrame = v }},
}

// canonicalMapping is a type mapping keyed by the layout of the type it maps,
// so that renaming a mapped type does not change the digest.
type canonicalMapping struct {
	Shape         string `json:"shape"`
	PrimitiveType bool   `json:"primitiveType"`
}

type canonicalSyscall struct {
	Number   int            `json:"number"`
	Inputs   []canonicalArg `json:"inputs"`
	Outputs  []canonicalArg `json:"outputs"`
	Returns  bool           `json:"returns"`
	ReadOnly bool           `json:"readOnly"`
	Errors   []int64        `json:"errors"`
}

type canonicalSyscalls struct {
	APIVersion     apiVersion         `json:"apiVersion"`
	InputCount     int                `json:"inputCount"`
	ImplicitErrors implicitErrors     `json:"implicitErrors"`
	TypeMappings   []canonicalMapping `json:"typeMappings"`
	Syscalls       []canonicalSyscall `json:"syscalls"`
}

// cPrimitive matches the C scalar names syscalls.yaml uses for primitive
// arguments.
var cPrimitive = regexp.MustCompile(`^(u?int(8|16|32|64|128)_t|bool)$`)

// cScalarAsXDR maps the C scalars that are an XDR built-in to that built-in's
// digest shape, so `uint32_t` and a typedef of `unsigned int` hash alike.
// Every other C scalar has no XDR equivalent and is hashed as written.
var cScalarAsXDR = map[string]string{
	"int32_t":  "int",
	"uint32_t": "unsigned int",
	"int64_t":  "hyper",
	"uint64_t": "unsigned hyper",
}

// syscallHostNamespace is where hogd's gen_syscall_inner_h writes argument
// type names, unqualified, so they are resolved from there: hogd, then the
// root.
const syscallHostNamespace = "hogd"

// argShape reduces a syscall argument's type name to its layout: a C scalar
// in its canonical form, otherwise the digest shape of the one declaration
// the name resolves to from the host namespace.
func argShape(m *Model, typename string) (string, error) {
	if cPrimitive.MatchString(typename) {
		if x, ok := cScalarAsXDR[typename]; ok {
			return x, nil
		}
		return typename, nil
	}
	name := strings.TrimPrefix(typename, "generated::")
	m.problems = nil
	r, ok := m.resolveType(scope{ns: syscallHostNamespace}, name)
	var s string
	if ok {
		s = m.digestDecl(r, nil)
	}
	if err := m.takeProblems(); err != nil {
		return "", fmt.Errorf("syscalls.yaml: argument type %q: %w", typename, err)
	}
	return s, nil
}

// canonicalArgs canonicalizes a syscall's inputs (input true) or outputs.
// primitive holds the base_names whose type mapping sets primitive_type; like
// hogd, it is matched against the typename as written. annotations holds, by
// argument name, its declared payload or code enums.
func canonicalArgs(m *Model, args []syscallArg, input bool, primitive map[string]bool, annotations map[string]argumentAnnotation) ([]canonicalArg, error) {
	out := []canonicalArg{}
	for _, a := range args {
		if !a.SpanArgument && a.Typename == "" {
			// hogd's generator needs a typename for every non-span argument.
			return nil, fmt.Errorf("argument %q is not a span and has no typename", a.Name)
		}
		mode := passByReference
		switch {
		case a.SpanArgument:
			mode = passSpan
		case input && !a.Optional && primitive[a.Typename]:
			mode = passByValue
		}
		// A span argument is raw bytes and may name no type.
		shape := ""
		if a.Typename != "" {
			var err error
			if shape, err = argShape(m, a.Typename); err != nil {
				return nil, err
			}
		}
		annotation := annotations[a.Name]
		if annotation.codes != nil {
			if a.SpanArgument || !(bitsetBases[shape] || (cPrimitive.MatchString(shape) && shape != "bool")) {
				return nil, fmt.Errorf("argument %q with codes must be an integer", a.Name)
			}
			shape += m.codesShape(annotation.codes)
			if err := m.takeProblems(); err != nil {
				return nil, fmt.Errorf("argument %q codes: %w", a.Name, err)
			}
		}
		if p := annotation.carried; p != nil {
			if !a.SpanArgument {
				return nil, fmt.Errorf("%s: argument %q is listed as carrying a type but is not a span", payloadsFile, a.Name)
			}
			m.problems = nil
			c := m.carrying(*p, nil)
			if err := m.takeProblems(); err != nil {
				return nil, fmt.Errorf("argument %q carries %s: %w", a.Name, p.inner.key, err)
			}
			shape += c
		}
		out = append(out, canonicalArg{Shape: shape, SpanArgument: a.SpanArgument, Optional: a.Optional, Mode: mode})
	}
	return out, nil
}

func syscallsDigest(m *Model, src []byte, arguments map[argumentKey]argumentAnnotation) (string, error) {
	var spec syscallYAML
	dec := yaml.NewDecoder(bytes.NewReader(src))
	dec.KnownFields(true)
	if err := dec.Decode(&spec); err != nil {
		return "", fmt.Errorf("syscalls.yaml: %w", err)
	}
	// Decode reads one document; a second would be left out of the digest.
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return "", fmt.Errorf("syscalls.yaml: more than one document")
	}
	enum := m.Enums[syscallErrorEnum]
	if enum == nil {
		return "", fmt.Errorf("enum %s is not declared", syscallErrorEnum)
	}
	if spec.APIVersion == nil {
		return "", fmt.Errorf("syscalls.yaml: syscall_api_version is missing")
	}
	c := canonicalSyscalls{APIVersion: *spec.APIVersion, InputCount: spec.InputCount}
	for _, ie := range implicitErrorNames {
		raw, ok := enum.Cases[ie.name]
		if !ok {
			return "", fmt.Errorf("%s has no case %s, which the syscall digest needs", syscallErrorEnum, ie.name)
		}
		v, err := m.digestIntChecked(enum.Namespace, raw)
		if err != nil {
			return "", fmt.Errorf("%s.%s: %w", syscallErrorEnum, ie.name, err)
		}
		ie.set(&c.ImplicitErrors, v)
	}
	mapped := map[string]bool{}
	primitive := map[string]bool{}
	for _, tm := range spec.TypeMappings {
		if mapped[tm.BaseName] {
			return "", fmt.Errorf("syscalls.yaml: duplicate type_mappings base_name %q", tm.BaseName)
		}
		mapped[tm.BaseName] = true
		primitive[tm.BaseName] = tm.PrimitiveType
		shape, err := argShape(m, tm.BaseName)
		if err != nil {
			return "", fmt.Errorf("type_mappings: %w", err)
		}
		c.TypeMappings = append(c.TypeMappings, canonicalMapping{shape, tm.PrimitiveType})
	}
	sort.Slice(c.TypeMappings, func(i, j int) bool {
		a, b := c.TypeMappings[i], c.TypeMappings[j]
		if a.Shape != b.Shape {
			return a.Shape < b.Shape
		}
		return !a.PrimitiveType && b.PrimitiveType
	})

	// Argument annotations name a syscall and argument by name; each must name
	// exactly one argument of exactly one syscall.
	annotations := map[string]map[string]argumentAnnotation{}
	for k, p := range arguments {
		if annotations[k.syscall] == nil {
			annotations[k.syscall] = map[string]argumentAnnotation{}
		}
		annotations[k.syscall][k.arg] = p
	}
	named := map[string]int{}
	for _, s := range spec.Syscalls {
		named[s.Name]++
	}
	for _, k := range sortedArgumentKeys(arguments) {
		if named[k.syscall] != 1 {
			return "", fmt.Errorf("%s: argument %s.%s: %d syscalls are named %q, want 1", payloadsFile, k.syscall, k.arg, named[k.syscall], k.syscall)
		}
	}

	seen := map[int]bool{}
	for _, s := range spec.Syscalls {
		if seen[s.Number] {
			return "", fmt.Errorf("syscalls.yaml: duplicate syscall number %d", s.Number)
		}
		seen[s.Number] = true
		args := map[string]int{}
		for _, a := range append(append([]syscallArg{}, s.Inputs...), s.Outputs...) {
			args[a.Name]++
		}
		for _, arg := range sortedKeys(annotations[s.Name]) {
			if args[arg] != 1 {
				return "", fmt.Errorf("%s: argument %s.%s: syscall %s has %d arguments named %q, want 1", payloadsFile, s.Name, arg, s.Name, args[arg], arg)
			}
		}
		ins, err := canonicalArgs(m, s.Inputs, true, primitive, annotations[s.Name])
		if err != nil {
			return "", fmt.Errorf("syscall %d: %w", s.Number, err)
		}
		outs, err := canonicalArgs(m, s.Outputs, false, primitive, annotations[s.Name])
		if err != nil {
			return "", fmt.Errorf("syscall %d: %w", s.Number, err)
		}
		cs := canonicalSyscall{
			Number: s.Number, Inputs: ins, Outputs: outs,
			Returns: true, ReadOnly: s.ReadOnly, Errors: []int64{},
		}
		if !s.Returns.IsZero() {
			var returns *bool
			if err := s.Returns.Decode(&returns); err != nil {
				return "", fmt.Errorf("syscalls.yaml: syscall %d returns: %w", s.Number, err)
			}
			if returns == nil {
				return "", fmt.Errorf("syscalls.yaml: syscall %d returns must be a boolean", s.Number)
			}
			cs.Returns = *returns
		}
		for _, e := range s.Errors {
			raw, ok := enum.Cases[e.Code]
			if !ok {
				return "", fmt.Errorf("syscalls.yaml: error code %s is not a case of %s", e.Code, syscallErrorEnum)
			}
			v, err := m.digestIntChecked(enum.Namespace, raw)
			if err != nil {
				return "", fmt.Errorf("%s.%s: %w", syscallErrorEnum, e.Code, err)
			}
			cs.Errors = append(cs.Errors, v)
		}
		sort.Slice(cs.Errors, func(i, j int) bool { return cs.Errors[i] < cs.Errors[j] })
		c.Syscalls = append(c.Syscalls, cs)
	}
	sort.Slice(c.Syscalls, func(i, j int) bool { return c.Syscalls[i].Number < c.Syscalls[j].Number })

	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return sha256Hex(string(b)), nil
}

// Render is the exact bytes committed as program-digests.json.
func (d *Digests) Render() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func generateDigests(repo string) ([]byte, error) {
	m, err := LoadWorkingTree(repo)
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(filepath.Join(repo, "syscalls.yaml"))
	if err != nil {
		return nil, err
	}
	payloads, err := os.ReadFile(filepath.Join(repo, payloadsFile))
	if err != nil {
		return nil, err
	}
	d, err := ComputeDigests(m, src, payloads)
	if err != nil {
		return nil, err
	}
	return d.Render()
}

// runDigests implements `xdrcompat digests`. It returns the process exit code:
// 0 success, 1 --check found a stale file, 2 any error.
func runDigests(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("digests", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", ".", "protocol repo working tree")
	out := fs.String("out", "", "write the digests to FILE")
	check := fs.String("check", "", "exit 1 unless FILE matches the digests of the working tree")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: xdrcompat digests [--repo DIR] [--check FILE | --out FILE]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	// The flag parser stops at the first positional argument, so one before
	// --check would leave the check unparsed and the run a no-op success.
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q (digests takes only flags)\n", fs.Arg(0))
		fs.Usage()
		return 2
	}
	// A flag given an empty path is still given: treating it as absent would
	// make `--check ""` a check of nothing that passes.
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for _, name := range []string{"out", "check"} {
		if set[name] && fs.Lookup(name).Value.String() == "" {
			fmt.Fprintf(stderr, "error: --%s needs a file path\n", name)
			return 2
		}
	}
	if set["out"] && set["check"] {
		fmt.Fprintln(stderr, "error: --check and --out are mutually exclusive")
		return 2
	}
	got, err := generateDigests(*repo)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	switch {
	case set["check"]:
		want, err := os.ReadFile(*check)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		if !bytes.Equal(got, want) {
			fmt.Fprintf(stderr, "%s is out of date: regenerate it with `go run . digests --repo %s --out %s` in scripts/xdrcompat\n", *check, *repo, *check)
			return 1
		}
	case set["out"]:
		if err := os.WriteFile(*out, got, 0o644); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
	default:
		if _, err := stdout.Write(got); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
	}
	return 0
}
