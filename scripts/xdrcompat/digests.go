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
	"sort"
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
	Program     int    `json:"program"`
	Version     int    `json:"version"`
	Procedure   int    `json:"procedure"`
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
	syscallErrorEnum   = "hogd.SyscallErrorCode"
	contractSpecFile   = "contract_spec.x"
	transactionTypeKey = "hogd.Transaction"
)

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

// ComputeDigests derives every digest from the model and the syscall spec.
func ComputeDigests(m *Model, syscallsYAML []byte) (*Digests, error) {
	procs, err := procedureDigests(m)
	if err != nil {
		return nil, err
	}
	sys, err := syscallsDigest(m, syscallsYAML)
	if err != nil {
		return nil, err
	}
	spec, err := contractSpecDigest(m)
	if err != nil {
		return nil, err
	}
	if _, ok := m.Structs[transactionTypeKey]; !ok {
		return nil, fmt.Errorf("struct %s is not declared", transactionTypeKey)
	}
	tx, err := m.declShapeChecked(transactionTypeKey)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", transactionTypeKey, err)
	}
	return &Digests{
		Format: digestFormat, Procedures: procs, Syscalls: sys,
		ContractSpec: spec, TransactionHash: sha256Hex(tx),
	}, nil
}

func procedureDigests(m *Model) ([]ProcedureDigest, error) {
	out := []ProcedureDigest{}
	for _, key := range sortedKeys(m.Programs) {
		prog := m.Programs[key]
		for vn, ver := range prog.Versions {
			for pn, p := range ver.Procs {
				args, ret, err := m.procShapeChecked(p, ver.Namespace)
				if err != nil {
					return nil, fmt.Errorf("%s v%d %s: %w", key, vn, p.Name, err)
				}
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
func contractSpecDigest(m *Model) (string, error) {
	var keys []string
	add := func(k, file string) {
		if file == contractSpecFile {
			keys = append(keys, k)
		}
	}
	for k, d := range m.Structs {
		add(k, d.Origin.Path)
	}
	for k, d := range m.Enums {
		add(k, d.Origin.Path)
	}
	for k, d := range m.Unions {
		add(k, d.Origin.Path)
	}
	for k, d := range m.Typedefs {
		add(k, d.Origin.Path)
	}
	if len(keys) == 0 {
		return "", fmt.Errorf("no types are declared in %s", contractSpecFile)
	}
	shapes := make([]string, len(keys))
	for i, k := range keys {
		s, err := m.declShapeChecked(k)
		if err != nil {
			return "", fmt.Errorf("%s: %w", k, err)
		}
		shapes[i] = s
	}
	sort.Strings(shapes)
	return sha256Hex(strings.Join(shapes, "\n")), nil
}

// The syscall digest hashes a canonical JSON encoding of the ABI-visible parts
// of syscalls.yaml: names and descriptions are not ABI.
type syscallYAML struct {
	InputCount   int `yaml:"syscall_input_count"`
	TypeMappings []struct {
		BaseName      string `yaml:"base_name"`
		PrimitiveType bool   `yaml:"primitive_type"`
	} `yaml:"type_mappings"`
	Syscalls []struct {
		Number   int          `yaml:"number"`
		Inputs   []syscallArg `yaml:"inputs"`
		Outputs  []syscallArg `yaml:"outputs"`
		Returns  *bool        `yaml:"returns"`
		ReadOnly bool         `yaml:"read_only"`
		Errors   []struct {
			Code string `yaml:"code"`
		} `yaml:"errors"`
	} `yaml:"syscalls"`
}

type syscallArg struct {
	Typename     string `yaml:"typename" json:"typename"`
	SpanArgument bool   `yaml:"span_argument" json:"spanArgument"`
	Optional     bool   `yaml:"optional" json:"optional"`
}

type canonicalSyscall struct {
	Number   int          `json:"number"`
	Inputs   []syscallArg `json:"inputs"`
	Outputs  []syscallArg `json:"outputs"`
	Returns  bool         `json:"returns"`
	ReadOnly bool         `json:"readOnly"`
	Errors   []int64      `json:"errors"`
}

type canonicalSyscalls struct {
	InputCount   int `json:"inputCount"`
	TypeMappings []struct {
		BaseName      string `json:"baseName"`
		PrimitiveType bool   `json:"primitiveType"`
	} `json:"typeMappings"`
	Syscalls []canonicalSyscall `json:"syscalls"`
}

func syscallsDigest(m *Model, src []byte) (string, error) {
	var spec syscallYAML
	if err := yaml.Unmarshal(src, &spec); err != nil {
		return "", fmt.Errorf("syscalls.yaml: %w", err)
	}
	enum := m.Enums[syscallErrorEnum]
	if enum == nil {
		return "", fmt.Errorf("enum %s is not declared", syscallErrorEnum)
	}
	c := canonicalSyscalls{InputCount: spec.InputCount}
	for _, tm := range spec.TypeMappings {
		c.TypeMappings = append(c.TypeMappings, struct {
			BaseName      string `json:"baseName"`
			PrimitiveType bool   `json:"primitiveType"`
		}{tm.BaseName, tm.PrimitiveType})
	}
	sort.Slice(c.TypeMappings, func(i, j int) bool { return c.TypeMappings[i].BaseName < c.TypeMappings[j].BaseName })

	seen := map[int]bool{}
	for _, s := range spec.Syscalls {
		if seen[s.Number] {
			return "", fmt.Errorf("syscalls.yaml: duplicate syscall number %d", s.Number)
		}
		seen[s.Number] = true
		cs := canonicalSyscall{
			Number: s.Number, Inputs: nonNilArgs(s.Inputs), Outputs: nonNilArgs(s.Outputs),
			Returns: s.Returns == nil || *s.Returns, ReadOnly: s.ReadOnly, Errors: []int64{},
		}
		for _, e := range s.Errors {
			raw, ok := enum.Cases[e.Code]
			if !ok {
				return "", fmt.Errorf("syscalls.yaml: error code %s is not a case of %s", e.Code, syscallErrorEnum)
			}
			v, ok := m.constInt(enum.Namespace, raw)
			if !ok {
				return "", fmt.Errorf("%s.%s = %q does not evaluate to an integer", syscallErrorEnum, e.Code, raw)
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

func nonNilArgs(a []syscallArg) []syscallArg {
	if a == nil {
		return []syscallArg{}
	}
	return a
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
	d, err := ComputeDigests(m, src)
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
	if *out != "" && *check != "" {
		fmt.Fprintln(stderr, "error: --check and --out are mutually exclusive")
		return 2
	}
	got, err := generateDigests(*repo)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	switch {
	case *check != "":
		want, err := os.ReadFile(*check)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		if !bytes.Equal(got, want) {
			fmt.Fprintf(stderr, "%s is out of date: regenerate it with `go run . digests --repo %s --out %s` in scripts/xdrcompat\n", *check, *repo, *check)
			return 1
		}
	case *out != "":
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
