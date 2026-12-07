package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Origin struct {
	Path string `json:"path"`
}

func (o Origin) String() string { return o.Path }

type TypeSpec struct {
	Base    string
	Pointer bool
	Suffix  string
	// Inline is the anonymous *Struct, *Union or *Enum declared in place of a
	// type name. Base then holds a flat rendering for the compatibility view;
	// the digest view reads Inline so that it never sees a type name as text.
	Inline any
}

func (t TypeSpec) String() string {
	star := ""
	if t.Pointer {
		star = "*"
	}
	return t.Base + star + t.Suffix
}

type Field struct {
	Name string
	Type TypeSpec
}

func (f Field) String() string { return strings.TrimSpace(f.Type.String() + " " + f.Name) }

type Proc struct {
	Name   string
	Ret    TypeSpec
	Args   []TypeSpec
	Origin Origin
}

func (p Proc) Signature() string {
	a := make([]string, len(p.Args))
	for i := range p.Args {
		a[i] = p.Args[i].String()
	}
	return fmt.Sprintf("%s %s(%s)", p.Ret.String(), p.Name, strings.Join(a, ", "))
}

// Version and Program numbers, and the keys of Procs, are XDR unsigned
// 32-bit integers on the wire, so they are stored as uint32 on every build.
type Version struct {
	Name, Namespace string
	Number          uint32
	Procs           map[uint32]Proc
	Origin          Origin
}
type Program struct {
	Name, Namespace string
	Number          uint32
	Versions        map[uint32]*Version
	Origins         []Origin
}

func (p *Program) QualifiedName() string { return qualify(p.Namespace, p.Name) }

type Struct struct {
	Name, Namespace string
	Fields          []Field
	Origin          Origin
}
type Enum struct {
	Name, Namespace string
	Cases           map[string]string
	Origin          Origin
}
type Arm struct {
	Labels []string
	Field  Field
}
type Union struct {
	Name, Namespace string
	Discriminant    Field
	Arms            []Arm
	Default         *Field
	Origin          Origin
}
type Typedef struct {
	Name, Namespace string
	Type            TypeSpec
	Origin          Origin
}
type Constant struct {
	Name, Namespace, Value string
	Origin                 Origin
}

type Model struct {
	Structs   map[string]*Struct
	Enums     map[string]*Enum
	Unions    map[string]*Union
	Typedefs  map[string]*Typedef
	Constants map[string]*Constant
	Programs  map[string]*Program

	// problems collects digest-mode failures; see problem.
	problems []string

	// carriers holds, per struct, union or typedef, the opaque fields whose
	// bytes are XDR of a declared type (digest-annotations.txt). Digest mode
	// only; nil when no payload list was loaded.
	carriers map[declRef]map[string]payload

	// bitsets maps each integer typedef that holds a bitset to the flag enum
	// whose values are its bits (digest-annotations.txt `bitset` entries).
	// Digest mode only.
	bitsets map[declRef]declRef

	// codes maps, per struct or union, each integer field that holds a case
	// of an enum to the enums whose values it may hold (digest-annotations.txt
	// `codes` entries). Digest mode only.
	codes map[declRef]map[string][]declRef
}

func newModel() *Model {
	return &Model{Structs: map[string]*Struct{}, Enums: map[string]*Enum{}, Unions: map[string]*Union{}, Typedefs: map[string]*Typedef{}, Constants: map[string]*Constant{}, Programs: map[string]*Program{}}
}
func qualify(ns, name string) string {
	if ns == "" {
		return name
	}
	return ns + "." + name
}

var (
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComment  = regexp.MustCompile(`//[^\n]*`)
	passthrough  = regexp.MustCompile(`(?m)^%[^\n]*$`)
	tokenPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z_0-9]*|0[xX][0-9a-fA-F]+|-?[0-9][0-9']*|[{}();=,<>&|+\-/\[\]*:]`)
	identStart   = regexp.MustCompile(`^[A-Za-z_]`)
)

func tokenize(src string) []string {
	src = blockComment.ReplaceAllString(src, " ")
	src = lineComment.ReplaceAllString(src, " ")
	src = passthrough.ReplaceAllString(src, " ")
	return tokenPattern.FindAllString(src, -1)
}

type parseError struct{ msg string }

func (e parseError) Error() string { return e.msg }
func failf(f string, a ...any)     { panic(parseError{fmt.Sprintf(f, a...)}) }

type cursor struct {
	toks []string
	i    int
}

func (c *cursor) peek(n int) string {
	if c.i+n < len(c.toks) {
		return c.toks[c.i+n]
	}
	return ""
}
func (c *cursor) next() string {
	t := c.peek(0)
	if t != "" {
		c.i++
	}
	return t
}
func (c *cursor) expect(w string) {
	if g := c.next(); g != w {
		failf("expected %q, got %q", w, g)
	}
}
func (c *cursor) accept(t string) bool {
	if c.peek(0) == t {
		c.i++
		return true
	}
	return false
}
func (c *cursor) done() bool { return c.i >= len(c.toks) }

var typeWords = map[string]bool{"unsigned": true, "int": true, "hyper": true, "float": true, "double": true, "quadruple": true, "bool": true, "void": true, "string": true, "opaque": true, "char": true, "short": true, "long": true}

func parseBase(c *cursor) string {
	var w []string
	for {
		t := c.peek(0)
		if t == "" || !identStart.MatchString(t) {
			break
		}
		if len(w) > 0 && !typeWords[t] {
			break
		}
		w = append(w, c.next())
		if !typeWords[w[len(w)-1]] {
			break
		}
	}
	if len(w) == 0 {
		failf("expected a type, got %q", c.peek(0))
	}
	return strings.Join(w, " ")
}
func parseSuffix(c *cursor) string {
	o, cl := "", ""
	if c.accept("<") {
		o, cl = "<", ">"
	} else if c.accept("[") {
		o, cl = "[", "]"
	} else {
		return ""
	}
	var b strings.Builder
	for c.peek(0) != "" && c.peek(0) != cl {
		b.WriteString(c.next())
	}
	c.expect(cl)
	return o + b.String() + cl
}
func parseTypeSpec(c *cursor) TypeSpec {
	t := TypeSpec{}
	t.Base, t.Inline = parseTypeOrInline(c)
	t.Pointer = c.accept("*")
	t.Suffix = parseSuffix(c)
	return t
}
func parseDeclaration(c *cursor) Field {
	t := parseTypeSpec(c)
	if t.Base == "void" {
		return Field{Type: t}
	}
	n := c.next()
	if n == "" {
		failf("expected declaration name")
	}
	if t.Suffix == "" {
		t.Suffix = parseSuffix(c)
	}
	return Field{Name: n, Type: t}
}
func parseValue(c *cursor, stops ...string) string {
	s := map[string]bool{}
	for _, x := range stops {
		s[x] = true
	}
	var b strings.Builder
	for c.peek(0) != "" && !s[c.peek(0)] {
		b.WriteString(c.next())
	}
	if b.Len() == 0 {
		failf("expected value")
	}
	return b.String()
}
func parseTypeOrInline(c *cursor) (string, any) {
	if c.peek(0) == "struct" && c.peek(1) == "{" {
		c.next()
		c.expect("{")
		var f []string
		var fields []Field
		for c.peek(0) != "" && c.peek(0) != "}" {
			d := parseDeclaration(c)
			f = append(f, d.Type.String())
			fields = append(fields, d)
			c.accept(";")
		}
		c.expect("}")
		return "struct{" + strings.Join(f, ";") + "}", &Struct{Fields: fields}
	}
	if c.peek(0) == "union" && c.peek(1) == "switch" {
		c.next()
		c.expect("switch")
		c.expect("(")
		d := parseDeclaration(c)
		c.expect(")")
		c.expect("{")
		a, def := parseArms(c)
		c.expect("}")
		return "union<" + d.Type.String() + ">{" + strings.Join(canonicalArms(a, def), ",") + "}", &Union{Discriminant: d, Arms: a, Default: def}
	}
	if c.peek(0) == "enum" && c.peek(1) == "{" {
		c.next()
		c.expect("{")
		var cs []string
		cases := map[string]string{}
		for c.peek(0) != "" && c.peek(0) != "}" {
			n := c.next()
			v := ""
			if c.accept("=") {
				v = parseValue(c, ",", "}")
			}
			cs = append(cs, n+"="+v)
			cases[n] = v
			c.accept(",")
		}
		c.expect("}")
		return "enum{" + strings.Join(cs, ",") + "}", &Enum{Cases: cases}
	}
	return parseBase(c), nil
}
func parseArms(c *cursor) ([]Arm, *Field) {
	var a []Arm
	var labels []string
	var def *Field
	for c.peek(0) != "" && c.peek(0) != "}" {
		if c.accept("case") {
			labels = append(labels, parseValue(c, ":"))
			c.expect(":")
			continue
		}
		if c.accept("default") {
			c.expect(":")
			f := parseDeclaration(c)
			def = &f
			c.accept(";")
			continue
		}
		f := parseDeclaration(c)
		a = append(a, Arm{Labels: append([]string{}, labels...), Field: f})
		labels = nil
		c.accept(";")
	}
	return a, def
}
func canonicalArms(a []Arm, def *Field) []string {
	p := make([]string, 0, len(a)+1)
	for _, x := range a {
		l := append([]string{}, x.Labels...)
		sort.Strings(l)
		p = append(p, strings.Join(l, "|")+"=>"+x.Field.Type.String())
	}
	if def != nil {
		p = append(p, "default=>"+def.Type.String())
	}
	sort.Strings(p)
	return p
}
func originPath(o string) string {
	if i := strings.Index(o, ":"); i >= 0 {
		return o[i+1:]
	}
	return o
}
func Parse(src string, m *Model, origin string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if pe, ok := r.(parseError); ok {
				err = fmt.Errorf("%s: %s", origin, pe.msg)
				return
			}
			panic(r)
		}
	}()
	p := parser{c: &cursor{toks: tokenize(src)}, m: m, origin: Origin{originPath(origin)}}
	p.body("")
	return nil
}

type parser struct {
	c      *cursor
	m      *Model
	origin Origin
}

func (p *parser) body(ns string) {
	for !p.c.done() && p.c.peek(0) != "}" {
		switch p.c.peek(0) {
		case ";":
			p.c.next()
		case "namespace":
			p.c.next()
			n := p.c.next()
			p.c.expect("{")
			p.body(qualify(ns, n))
			p.c.expect("}")
			p.c.accept(";")
		case "struct":
			p.parseStruct(ns)
		case "enum":
			p.parseEnum(ns)
		case "union":
			p.parseUnion(ns)
		case "typedef":
			p.parseTypedef(ns)
		case "const":
			p.parseConst(ns)
		case "program":
			p.parseProgram(ns)
		default:
			p.c.next()
		}
	}
}
func putUnique[T any](b map[string]T, k, kind string, v T) {
	if _, ok := b[k]; ok {
		failf("duplicate %s %s", kind, k)
	}
	b[k] = v
}
func (p *parser) parseStruct(ns string) {
	p.c.expect("struct")
	n := p.c.next()
	p.c.expect("{")
	var f []Field
	for p.c.peek(0) != "" && p.c.peek(0) != "}" {
		f = append(f, parseDeclaration(p.c))
		p.c.accept(";")
	}
	p.c.expect("}")
	p.c.accept(";")
	k := qualify(ns, n)
	putUnique(p.m.Structs, k, "struct", &Struct{n, ns, f, p.origin})
}
func (p *parser) parseEnum(ns string) {
	p.c.expect("enum")
	n := p.c.next()
	p.c.expect("{")
	cs := map[string]string{}
	for p.c.peek(0) != "" && p.c.peek(0) != "}" {
		cn := p.c.next()
		v := ""
		if p.c.accept("=") {
			v = parseValue(p.c, ",", "}")
		}
		if _, ok := cs[cn]; ok {
			failf("duplicate enum case %s.%s", n, cn)
		}
		cs[cn] = v
		p.c.accept(",")
	}
	p.c.expect("}")
	p.c.accept(";")
	k := qualify(ns, n)
	putUnique(p.m.Enums, k, "enum", &Enum{n, ns, cs, p.origin})
}
func (p *parser) parseUnion(ns string) {
	p.c.expect("union")
	n := p.c.next()
	p.c.expect("switch")
	p.c.expect("(")
	d := parseDeclaration(p.c)
	p.c.expect(")")
	p.c.expect("{")
	a, def := parseArms(p.c)
	p.c.expect("}")
	p.c.accept(";")
	k := qualify(ns, n)
	putUnique(p.m.Unions, k, "union", &Union{n, ns, d, a, def, p.origin})
}
func (p *parser) parseTypedef(ns string) {
	p.c.expect("typedef")
	f := parseDeclaration(p.c)
	p.c.accept(";")
	k := qualify(ns, f.Name)
	putUnique(p.m.Typedefs, k, "typedef", &Typedef{f.Name, ns, f.Type, p.origin})
}
func (p *parser) parseConst(ns string) {
	p.c.expect("const")
	n := p.c.next()
	p.c.expect("=")
	v := parseValue(p.c, ";")
	p.c.expect(";")
	k := qualify(ns, n)
	putUnique(p.m.Constants, k, "constant", &Constant{n, ns, v, p.origin})
}
func (p *parser) parseProgram(ns string) {
	p.c.expect("program")
	n := p.c.next()
	p.c.expect("{")
	vs := map[uint32]*Version{}
	for p.c.peek(0) != "" && p.c.peek(0) != "}" {
		if !p.c.accept("version") {
			failf("expected version in program %s, got %q", n, p.c.peek(0))
		}
		vn := p.c.next()
		p.c.expect("{")
		ps := map[uint32]Proc{}
		for p.c.peek(0) != "" && p.c.peek(0) != "}" {
			ret := parseTypeSpec(p.c)
			pn := p.c.next()
			p.c.expect("(")
			var args []TypeSpec
			for p.c.peek(0) != "" && p.c.peek(0) != ")" {
				a := parseTypeSpec(p.c)
				if a.Base != "void" {
					args = append(args, a)
				}
				if !p.c.accept(",") && p.c.peek(0) != ")" {
					failf("expected comma in %s", pn)
				}
			}
			p.c.expect(")")
			p.c.expect("=")
			num := parseRPCNumber(parseValue(p.c, ";"), "procedure")
			p.c.accept(";")
			if _, ok := ps[num]; ok {
				failf("duplicate procedure number %d in %s.%s", num, n, vn)
			}
			ps[num] = Proc{pn, ret, args, p.origin}
		}
		p.c.expect("}")
		p.c.expect("=")
		vnum := parseRPCNumber(parseValue(p.c, ";"), "version")
		p.c.accept(";")
		if _, ok := vs[vnum]; ok {
			failf("duplicate version number %d in program %s", vnum, n)
		}
		vs[vnum] = &Version{vn, ns, vnum, ps, p.origin}
	}
	p.c.expect("}")
	p.c.expect("=")
	pnum := parseRPCNumber(parseValue(p.c, ";"), "program")
	p.c.accept(";")
	k := qualify(ns, n)
	if old, ok := p.m.Programs[k]; ok {
		if old.Number != pnum {
			failf("duplicate program %s has numbers 0x%x and 0x%x", k, old.Number, pnum)
		}
		for x, v := range vs {
			if _, dup := old.Versions[x]; dup {
				failf("duplicate version number %d in program %s", x, k)
			}
			old.Versions[x] = v
		}
		old.Origins = append(old.Origins, p.origin)
		return
	}
	p.m.Programs[k] = &Program{n, ns, pnum, vs, []Origin{p.origin}}
}

// parseRPCNumber parses a program, version or procedure number. Each is an
// XDR unsigned 32-bit integer on the wire, so the value is the same on every
// build whatever the width of int. As in XDR, a 0x prefix is hex, any other
// leading 0 is octal, and anything else is decimal; `'` separates digits.
func parseRPCNumber(t, what string) uint32 {
	s, base := strings.ReplaceAll(t, "'", ""), 10
	switch {
	case strings.HasPrefix(strings.ToLower(s), "0x"):
		s, base = s[2:], 16
	case len(s) > 1 && s[0] == '0':
		s, base = s[1:], 8
	}
	n, err := strconv.ParseUint(s, base, 32)
	if err != nil {
		failf("bad %s number %q: want an XDR unsigned 32-bit integer", what, t)
	}
	return uint32(n)
}

func (m *Model) hasType(k string) bool {
	return m.Structs[k] != nil || m.Enums[k] != nil || m.Unions[k] != nil || m.Typedefs[k] != nil
}
func (m *Model) typeKeys() map[string]bool {
	o := map[string]bool{}
	for k := range m.Structs {
		o[k] = true
	}
	for k := range m.Enums {
		o[k] = true
	}
	for k := range m.Unions {
		o[k] = true
	}
	for k := range m.Typedefs {
		o[k] = true
	}
	return o
}
func (m *Model) lookup(ns, n string) (string, bool) {
	if typeWords[n] || strings.Contains(n, "{") {
		return n, true
	}
	if k := qualify(ns, n); m.hasType(k) {
		return k, true
	}
	var got string
	count := 0
	for k := range m.typeKeys() {
		if k == n || strings.HasSuffix(k, "."+n) {
			got = k
			count++
		}
	}
	return got, count == 1
}

// constLookup resolves v by one level, returning the value as declared and
// whether v named a constant at all. An unresolvable name returns itself.
func (m *Model) constLookup(ns, v string) (string, bool) {
	if c := m.Constants[qualify(ns, v)]; c != nil {
		return c.Value, true
	}
	got := ""
	count := 0
	for k, c := range m.Constants {
		if k == v || strings.HasSuffix(k, "."+v) {
			got = c.Value
			count++
		}
	}
	if count == 1 {
		return got, true
	}
	return v, false
}

// constValue resolves v to a terminal value, following constant aliases.
//
// A constant may name another constant (`const LIMIT = BASE;`). Resolving only
// one level leaves the canonical layout as the alias name, identical on both
// revisions, so a change to the terminal value reports nothing even though the
// encoded width moved — a silent wire break. Follow the chain to its end.
//
// A cycle terminates deterministically at the name that closed it; such input
// is malformed, and looping would be worse than an arbitrary answer.
func (m *Model) constValue(ns, v string) string {
	seen := map[string]bool{}
	cur := v
	for !seen[cur] {
		seen[cur] = true
		next, ok := m.constLookup(ns, cur)
		if !ok || next == cur {
			return next
		}
		cur = next
	}
	return cur
}

// constInt evaluates a constant name or literal to an integer, following alias
// chains and accepting decimal and hex spellings with the C++14 digit separator
// `'` the repository's .x files use (`2'000'000`).
func (m *Model) constInt(ns, name string) (int64, bool) {
	v := m.constValue(ns, name)
	if strings.Contains(v, "_") {
		// strconv's base-0 syntax accepts `_` separators; XDR does not.
		return 0, false
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(v, "'", ""), 0, 64)
	return n, err == nil
}

// numeric renders v as a decimal integer when it evaluates to one, so two
// spellings of one value compare equal; otherwise it returns the resolved text.
func (m *Model) numeric(ns, v string) string {
	if n, ok := m.constInt(ns, v); ok {
		return strconv.FormatInt(n, 10)
	}
	return m.constValue(ns, v)
}
func suffixParts(s string) (string, string) {
	if len(s) < 2 {
		return "", s
	}
	return s[:1], s[1 : len(s)-1]
}
func (m *Model) wireType(t TypeSpec, ns string, seen map[string]bool) string {
	return m.shapeType(t, ns, sortedKeys(seen))
}
func (m *Model) wireDecl(k string, seen map[string]bool) string {
	return m.shapeDecl(k, sortedKeys(seen))
}

// problem records a construct the digest view cannot reduce to numbers and
// structure. A digest that embedded the name or raw text instead would change
// when a type is renamed, so digest callers read the problems through
// declShapeChecked and procShapeChecked and fail rather than emit it.
func (m *Model) problem(format string, args ...any) {
	m.problems = append(m.problems, fmt.Sprintf(format, args...))
}

func (m *Model) takeProblems() error {
	if len(m.problems) == 0 {
		return nil
	}
	p := sortedUnique(m.problems)
	m.problems = nil
	return fmt.Errorf("cannot canonicalize for a digest: %s", strings.Join(p, "; "))
}

func sortedUnique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// isPrimitive reports whether every word of a base type is an XDR built-in,
// as in `unsigned int` or `opaque`.
func isPrimitive(b string) bool {
	w := strings.Fields(b)
	for _, x := range w {
		if !typeWords[x] {
			return false
		}
	}
	return len(w) > 0
}

// shapeType and shapeDecl are the compatibility view of a type: the stack
// holds declaration keys, and a recursive reference carries the type's key.
func (m *Model) shapeType(t TypeSpec, ns string, stack []string) string {
	b := t.Base
	if k, ok := m.lookup(ns, b); ok && m.hasType(k) {
		b = m.shapeDecl(k, stack)
	}
	if t.Pointer {
		b = "optional(" + b + ")"
	}
	if t.Suffix != "" {
		kind, bound := suffixParts(t.Suffix)
		if bound != "" {
			bound = m.numeric(ns, bound)
		}
		if kind == "[" {
			b = "fixed[" + bound + "](" + b + ")"
		} else {
			b = "var<" + bound + ">(" + b + ")"
		}
	}
	return b
}
func (m *Model) shapeDecl(k string, stack []string) string {
	for _, x := range stack {
		if x == k {
			return "recursive(" + k + ")"
		}
	}
	n := append(append([]string(nil), stack...), k)
	if d := m.Typedefs[k]; d != nil {
		return m.shapeType(d.Type, d.Namespace, n)
	}
	if d := m.Structs[k]; d != nil {
		p := make([]string, len(d.Fields))
		for i, f := range d.Fields {
			p[i] = m.shapeType(f.Type, d.Namespace, n)
		}
		return "struct(" + strings.Join(p, ",") + ")"
	}
	if m.Enums[k] != nil {
		// Every XDR enum is one 32-bit integer. In compat mode its cases
		// constrain valid values (checked separately by R4) but add no bytes.
		return "enum"
	}
	if d := m.Unions[k]; d != nil {
		return m.shapeUnion(d, n)
	}
	return k
}
func (m *Model) shapeUnion(u *Union, stack []string) string {
	var p []string
	for _, a := range u.Arms {
		l := make([]string, len(a.Labels))
		for i, x := range a.Labels {
			l[i] = m.unionLabelValue(u, x)
		}
		sort.Strings(l)
		p = append(p, strings.Join(l, "|")+"=>"+m.shapeType(a.Field.Type, u.Namespace, stack))
	}
	if u.Default != nil {
		p = append(p, "default=>"+m.shapeType(u.Default.Type, u.Namespace, stack))
	}
	sort.Strings(p)
	return "union(" + m.shapeType(u.Discriminant.Type, u.Namespace, stack) + ";" + strings.Join(p, ",") + ")"
}
func (m *Model) unionLabelValue(u *Union, value string) string {
	value = m.constValue(u.Namespace, value)
	if key, ok := m.lookup(u.Namespace, u.Discriminant.Type.Base); ok {
		if enum := m.Enums[key]; enum != nil {
			if enumValue, present := enum.Cases[value]; present {
				return m.numeric(enum.Namespace, enumValue)
			}
		}
	}
	return m.numeric(u.Namespace, value)
}

// The digest view. Names never appear in a digest shape, so every name is
// resolved to exactly one declaration in the context that wrote it, and
// anything that cannot be is a problem rather than a guess.

// declKind says which of the model's maps holds a declaration. One qualified
// name may be declared once per kind, in different files (contract.x's enum
// hogd.ContractType and contract_spec.x's union of the same name).
type declKind int

const (
	kindStruct declKind = iota
	kindEnum
	kindUnion
	kindTypedef
)

func (k declKind) String() string {
	switch k {
	case kindStruct:
		return "struct"
	case kindEnum:
		return "enum"
	case kindUnion:
		return "union"
	}
	return "typedef"
}

// declRef identifies one named declaration.
type declRef struct {
	kind declKind
	key  string
}

// scope is where a name is written: the namespace and the file of the
// declaration or procedure that contains it.
type scope struct {
	ns, file string
}

// frame is one node on the digest declaration stack. id is a declRef for a
// named declaration and the *Struct or *Union pointer for an inline body, so
// both are recognized when a recursive reference returns to them. structural
// frames emit a struct( or union( node; typedef frames emit none. via is the
// payload specialization a struct or union is rendered with when it is
// reached through a typedef the payload list names (payloadSpecialization),
// so one generic container reached through two such typedefs is two frames:
// it is a recursive reference only when it returns with the same payloads.
type frame struct {
	id         any
	structural bool
	via        string
}

// declsNamed lists every declaration whose qualified name is key.
func (m *Model) declsNamed(key string) []declRef {
	var out []declRef
	if m.Structs[key] != nil {
		out = append(out, declRef{kindStruct, key})
	}
	if m.Enums[key] != nil {
		out = append(out, declRef{kindEnum, key})
	}
	if m.Unions[key] != nil {
		out = append(out, declRef{kindUnion, key})
	}
	if m.Typedefs[key] != nil {
		out = append(out, declRef{kindTypedef, key})
	}
	return out
}

func (m *Model) declFile(r declRef) string {
	switch r.kind {
	case kindStruct:
		return m.Structs[r.key].Origin.Path
	case kindEnum:
		return m.Enums[r.key].Origin.Path
	case kindUnion:
		return m.Unions[r.key].Origin.Path
	default:
		return m.Typedefs[r.key].Origin.Path
	}
}

func (m *Model) declScope(r declRef) scope {
	switch r.kind {
	case kindStruct:
		return scope{m.Structs[r.key].Namespace, m.Structs[r.key].Origin.Path}
	case kindEnum:
		return scope{m.Enums[r.key].Namespace, m.Enums[r.key].Origin.Path}
	case kindUnion:
		return scope{m.Unions[r.key].Namespace, m.Unions[r.key].Origin.Path}
	default:
		return scope{m.Typedefs[r.key].Namespace, m.Typedefs[r.key].Origin.Path}
	}
}

// resolveType finds the one declaration a type name written in sc denotes.
// It tries the writer's namespace and then each enclosing namespace out to the
// root. Where one qualified name has several declarations, the one in the
// writer's file wins. If no enclosing namespace declares the name, a single
// declaration of it in any other namespace is taken. Anything else, including
// two candidates, is a problem.
func (m *Model) resolveType(sc scope, name string) (declRef, bool) {
	pick := func(c []declRef) (declRef, bool) {
		if len(c) == 1 {
			return c[0], true
		}
		var same []declRef
		for _, r := range c {
			if m.declFile(r) == sc.file {
				same = append(same, r)
			}
		}
		if len(same) == 1 {
			return same[0], true
		}
		m.problem("type %q is ambiguous where it is referenced (namespace %q, file %q)", name, sc.ns, sc.file)
		return declRef{}, false
	}
	for ns := sc.ns; ; {
		if c := m.declsNamed(qualify(ns, name)); len(c) > 0 {
			return pick(c)
		}
		if ns == "" {
			break
		}
		if i := strings.LastIndex(ns, "."); i >= 0 {
			ns = ns[:i]
		} else {
			ns = ""
		}
	}
	var c []declRef
	for _, k := range sortedKeys(m.typeKeys()) {
		if strings.HasSuffix(k, "."+name) {
			c = append(c, m.declsNamed(k)...)
		}
	}
	if len(c) == 1 {
		return c[0], true
	}
	if len(c) == 0 {
		m.problem("type %q does not resolve to a declaration (referenced from namespace %q)", name, sc.ns)
	} else {
		m.problem("type %q is ambiguous where it is referenced (namespace %q, file %q)", name, sc.ns, sc.file)
	}
	return declRef{}, false
}

// maxXDRBound is the largest XDR length, and the bound an omitted `<>` means.
const maxXDRBound = 0xffffffff

// enclosing returns the namespace that encloses ns, and false at the root.
func enclosing(ns string) (string, bool) {
	if ns == "" {
		return "", false
	}
	if i := strings.LastIndex(ns, "."); i >= 0 {
		return ns[:i], true
	}
	return "", true
}

// isLiteral reports whether v is written as a number rather than a name.
func isLiteral(v string) bool {
	return v != "" && (v[0] == '-' || (v[0] >= '0' && v[0] <= '9'))
}

// namedValue is a constant, or an enum member, that a name denotes: id
// identifies it, and value is what it is defined as, written in namespace ns.
type namedValue struct {
	id, value, ns string
	// enum is the enum a member belongs to; nil for a constant.
	enum *Enum
}

// namedValuesIn lists the constant and the members of named enums declared in
// namespace ns under name.
func (m *Model) namedValuesIn(ns, name string) []namedValue {
	var out []namedValue
	if c := m.Constants[qualify(ns, name)]; c != nil {
		out = append(out, namedValue{"const " + qualify(ns, name), c.Value, c.Namespace, nil})
	}
	for _, k := range sortedKeys(m.Enums) {
		e := m.Enums[k]
		if v, ok := e.Cases[name]; ok && e.Namespace == ns {
			out = append(out, namedValue{"member " + k + "." + name, v, e.Namespace, e})
		}
	}
	return out
}

// digestName finds the integer constant a name written in namespace ns
// denotes, as resolveType does for a type: the writer's namespace, then each
// enclosing namespace out to the root; failing those, the one of that name in
// another namespace. A member of a named enum is such a constant too, as in XDR, where `enum Size { LIMIT = 16 };` makes LIMIT
// usable as an array bound. found is false when nothing has the name. Two
// candidates in one namespace, or two elsewhere, are a problem, reported with
// ok false.
func (m *Model) digestName(ns, name string) (v namedValue, found, ok bool) {
	pick := func(c []namedValue) (namedValue, bool, bool) {
		if len(c) == 1 {
			return c[0], true, true
		}
		m.problem("constant %q is ambiguous where it is referenced (namespace %q)", name, ns)
		return namedValue{}, true, false
	}
	if c := m.namedValuesInScope(ns, name); len(c) > 0 {
		return pick(c)
	}
	c := m.namedValuesElsewhere(name)
	if len(c) == 0 {
		return namedValue{}, false, true
	}
	return pick(c)
}

// namedValuesInScope lists the candidates for name in the first namespace,
// from ns out to the root, that declares it.
func (m *Model) namedValuesInScope(ns, name string) []namedValue {
	for n, more := ns, true; more; n, more = enclosing(n) {
		if c := m.namedValuesIn(n, name); len(c) > 0 {
			return c
		}
	}
	return nil
}

// namedValuesElsewhere lists the constants and the members of named enums of
// that name in any namespace. It is consulted only when no
// namespace in scope declares the name, so those found here are all
// elsewhere.
func (m *Model) namedValuesElsewhere(name string) []namedValue {
	var c []namedValue
	for _, k := range sortedKeys(m.Constants) {
		if strings.HasSuffix(k, "."+name) {
			x := m.Constants[k]
			c = append(c, namedValue{"const " + k, x.Value, x.Namespace, nil})
		}
	}
	for _, k := range sortedKeys(m.Enums) {
		if v, ok := m.Enums[k].Cases[name]; ok {
			c = append(c, namedValue{"member " + k + "." + name, v, m.Enums[k].Namespace, m.Enums[k]})
		}
	}
	return c
}

// labelTerminal follows a union label written in namespace ns through
// constant aliases. Each hop is resolved where the constant holding it is
// declared: first among the constants and named-enum members visible there
// (that namespace out to the root), then among the cases of the discriminant
// enum, and only then in another namespace. It stops at a literal, at an enum
// member (returned as member), at a case of the discriminant (term is its
// name), or at a name nothing declares. An ambiguous name or a cycle is a
// problem, reported with ok false.
func (m *Model) labelTerminal(ns, v string, disc *Enum, isBool bool) (term string, member *namedValue, ok bool) {
	seen := map[string]bool{}
	for !isLiteral(v) {
		if isBool && (v == "TRUE" || v == "FALSE") {
			return v, nil, true
		}
		c := m.namedValuesInScope(ns, v)
		if len(c) == 0 && disc != nil {
			if _, isCase := disc.Cases[v]; isCase {
				return v, nil, true
			}
		}
		if len(c) == 0 {
			c = m.namedValuesElsewhere(v)
		}
		switch {
		case len(c) == 0:
			return v, nil, true
		case len(c) > 1:
			m.problem("union label %q is ambiguous where it is written (namespace %q)", v, ns)
			return v, nil, false
		}
		if c[0].enum != nil {
			return v, &c[0], true
		}
		if seen[c[0].id] {
			m.problem("%s is defined in terms of itself", c[0].id)
			return v, nil, false
		}
		seen[c[0].id] = true
		v, ns = c[0].value, c[0].ns
	}
	return v, nil, true
}

// digestTerminal follows a value written in namespace ns through constant
// aliases and enum members to the literal or other name it ends at. Each hop is resolved in the namespace of the constant or
// enum that wrote it. ok is false on an ambiguous name or a cycle, both
// recorded as problems.
func (m *Model) digestTerminal(ns, v string) (string, bool) {
	seen := map[string]bool{}
	for !isLiteral(v) {
		c, found, ok := m.digestName(ns, v)
		if !ok {
			return v, false
		}
		if !found {
			return v, true
		}
		if seen[c.id] {
			m.problem("%s is defined in terms of itself", c.id)
			return v, false
		}
		seen[c.id] = true
		v, ns = c.value, c.ns
	}
	return v, true
}

// digestInt evaluates an integer literal, constant name or enum member
// written in namespace ns, following aliases where they are declared.
func (m *Model) digestInt(ns, v string) (int64, bool) {
	term, ok := m.digestTerminal(ns, v)
	if !ok {
		return 0, false
	}
	return parseXDRInt(term)
}

// parseXDRInt reads an XDR integer literal: an optional `-`, then `0x` hex,
// a leading `0` octal, or decimal, with `'` as a digit separator between
// digits. Other prefixes (0b, 0o) and `_` are not XDR and fail.
func parseXDRInt(s string) (int64, bool) {
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	if s == "" || strings.HasPrefix(s, "'") || strings.HasSuffix(s, "'") || strings.Contains(s, "''") {
		return 0, false
	}
	s = strings.ReplaceAll(s, "'", "")
	base := 10
	switch {
	case len(s) > 2 && (s[:2] == "0x" || s[:2] == "0X"):
		s, base = s[2:], 16
	case len(s) > 1 && s[0] == '0':
		s, base = s[1:], 8
	}
	// With an explicit base, ParseUint accepts digits only: no sign, prefix
	// or `_`.
	u, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		return 0, false
	}
	if neg {
		if u > 1<<63 {
			return 0, false
		}
		return -int64(u), true
	}
	if u > 1<<63-1 {
		return 0, false
	}
	return int64(u), true
}

// digestIntChecked is digestInt for a caller outside a shape computation: it
// returns the problems as an error.
func (m *Model) digestIntChecked(ns, v string) (int64, error) {
	m.problems = nil
	n, ok := m.digestInt(ns, v)
	if err := m.takeProblems(); err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("%q does not evaluate to an integer", v)
	}
	return n, nil
}

// canonicalScalar gives equivalent spellings of one built-in type one form.
func canonicalScalar(b string) string {
	if b == "unsigned" {
		return "unsigned int"
	}
	return b
}

func (m *Model) digestType(t TypeSpec, sc scope, stack []frame) string {
	var b string
	switch {
	case t.Inline != nil:
		b = m.digestInline(t.Inline, sc, stack)
	case isPrimitive(t.Base):
		b = canonicalScalar(t.Base)
	default:
		if r, ok := m.resolveType(sc, t.Base); ok {
			b = m.digestDecl(r, stack)
		}
	}
	if t.Pointer {
		b = "optional(" + b + ")"
	}
	if t.Suffix != "" {
		kind, bound := suffixParts(t.Suffix)
		if bound != "" {
			n, ok := m.digestInt(sc.ns, bound)
			switch {
			case !ok:
				m.problem("bound %q does not evaluate to an integer", bound)
			case n < 0 || n > maxXDRBound:
				m.problem("bound %q is %d, outside 0..%d", bound, n, int64(maxXDRBound))
			}
			bound = strconv.FormatInt(n, 10)
			// An omitted variable bound is the maximum, so `<>` and
			// `<0xffffffff>` admit the same lengths with the same bytes.
			if kind == "<" && n == maxXDRBound {
				bound = ""
			}
		}
		if kind == "[" {
			b = "fixed[" + bound + "](" + b + ")"
		} else {
			b = "var<" + bound + ">(" + b + ")"
		}
	}
	return b
}

func (m *Model) digestDecl(r declRef, stack []frame) string {
	return m.digestDeclCarrying(r, stack, nil)
}

// digestDeclCarrying is digestDecl for a struct or union reached through a
// typedef whose payload entries (via) say what some of its opaque fields
// carry. The struct's or union's own entries apply as well; loadPayloads
// rejects a field listed both ways.
func (m *Model) digestDeclCarrying(r declRef, stack []frame, via map[string]payload) string {
	f := frame{r, r.kind != kindTypedef, payloadSpecialization(via)}
	if s, done := m.digestBackReference(f, stack); done {
		return s
	}
	n := append(append([]frame(nil), stack...), f)
	sc := m.declScope(r)
	carry := m.carriers[r]
	if len(via) > 0 {
		merged := map[string]payload{}
		for k, v := range carry {
			merged[k] = v
		}
		for k, v := range via {
			merged[k] = v
		}
		carry = merged
	}
	switch r.kind {
	case kindTypedef:
		t := m.Typedefs[r.key].Type
		if len(carry) > 0 {
			// loadPayloads admitted this typedef only as a plain name for a
			// struct or union, so its shape is that declaration's.
			if target, ok := m.resolveType(sc, t.Base); ok {
				return m.digestDeclCarrying(target, n, carry)
			}
			return ""
		}
		s := m.digestType(t, sc, n)
		if e, ok := m.bitsets[r]; ok {
			// The bits mean the flag values, so moving a flag changes what
			// the same integer says.
			s += "flags(" + m.shapeEnum(m.Enums[e.key]) + ")"
		}
		return s
	case kindStruct:
		return m.digestStruct(m.Structs[r.key], sc, n, carry, m.codes[r])
	case kindEnum:
		return m.shapeEnum(m.Enums[r.key])
	default:
		return m.digestUnion(m.Unions[r.key], sc, n, carry, m.codes[r])
	}
}

// digestInline renders an anonymous struct, union or enum written in sc. A
// struct or union body is a frame of its own, identified by its pointer, so
// a reference back to it (through the typedef that names it) is recursive.
func (m *Model) digestInline(d any, sc scope, stack []frame) string {
	switch d := d.(type) {
	case *Struct, *Union:
		f := frame{d, true, ""}
		if s, done := m.digestBackReference(f, stack); done {
			return s
		}
		n := append(append([]frame(nil), stack...), f)
		// An anonymous body has no name to list in the payload list.
		if s, ok := d.(*Struct); ok {
			return m.digestStruct(s, sc, n, nil, nil)
		}
		return m.digestUnion(d.(*Union), sc, n, nil, nil)
	case *Enum:
		return m.shapeEnum(inlineEnum(d, sc))
	}
	m.problem("unknown inline declaration %T", d)
	return ""
}

// inlineEnum is an anonymous enum with the namespace its case values are
// evaluated in.
func inlineEnum(e *Enum, sc scope) *Enum {
	c := *e
	c.Namespace = sc.ns
	return &c
}

// digestStruct renders a struct. carry lists the fields whose opaque bytes are
// XDR of a declared type; each such field's shape is followed by
// carrying(one|many,<shape of that type>). codes lists the integer fields that
// hold a case of an enum; each such field's shape is followed by
// codes(<shapes of those enums>).
func (m *Model) digestStruct(d *Struct, sc scope, stack []frame, carry map[string]payload, codes map[string][]declRef) string {
	p := make([]string, len(d.Fields))
	for i, f := range d.Fields {
		p[i] = m.digestField(f, sc, stack, carry, codes)
	}
	return "struct(" + strings.Join(p, ",") + ")"
}

// digestField is the shape of a struct field or union arm, with what its
// bytes carry, or the codes its integer holds, when the payload list says.
func (m *Model) digestField(f Field, sc scope, stack []frame, carry map[string]payload, codes map[string][]declRef) string {
	s := m.digestType(f.Type, sc, stack)
	if p, ok := carry[f.Name]; ok && f.Name != "" {
		s += m.carrying(p, stack)
	}
	if e, ok := codes[f.Name]; ok && f.Name != "" {
		s += m.codesShape(e)
	}
	return s
}
func (m *Model) shapeEnum(d *Enum) string {
	return "enum(" + strings.Join(m.enumValues(d), ",") + ")"
}

// digestBackReference decides whether f, about to be entered, is a recursive
// reference to a frame already on the stack.
//
// Only struct and union frames (named or inline) emit a node, so only they
// are targets, and recursive#k counts only them: k is the number of struct and
// union nodes between the reference and the node it repeats. A typedef emits
// no node of its own; one already on the stack is expanded again, which
// reaches the struct or union that closes the cycle. A cycle made of typedefs
// alone has no such node and is a digest problem.
func (m *Model) digestBackReference(f frame, stack []frame) (string, bool) {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].id != f.id || stack[i].via != f.via {
			continue
		}
		depth := 0
		for _, x := range stack[i+1:] {
			if x.structural {
				depth++
			}
		}
		if f.structural {
			return "recursive#" + strconv.Itoa(depth), true
		}
		if depth == 0 {
			m.problem("typedef %q is recursive without an enclosing struct or union", f.id.(declRef).key)
			return "recursive", true
		}
		return "", false
	}
	return "", false
}

// enumValues lists an enum's case values sorted numerically. A value that
// does not evaluate is a digest problem; it sorts last, as text, so the
// output stays stable.
func (m *Model) enumValues(e *Enum) []string {
	type val struct {
		n  int64
		ok bool
		s  string
	}
	vs := make([]val, 0, len(e.Cases))
	for _, raw := range e.Cases {
		n, ok := m.digestInt(e.Namespace, raw)
		s := raw
		if ok {
			s = strconv.FormatInt(n, 10)
		} else {
			m.problem("enum case value %q does not evaluate to an integer", raw)
		}
		vs = append(vs, val{n, ok, s})
	}
	sort.Slice(vs, func(i, j int) bool {
		a, b := vs[i], vs[j]
		if a.ok != b.ok {
			return a.ok
		}
		if a.ok && a.n != b.n {
			return a.n < b.n
		}
		return a.s < b.s
	})
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.s
	}
	return out
}

// digestUnion renders a union as one label=>payload pair per label, so
// `case A: case B: void;` and separate `case A: void; case B: void;` arms,
// which encode identically, have one shape. Pairs sort by label value, with
// default last; a label value that appears twice is a digest problem.
func (m *Model) digestUnion(u *Union, sc scope, stack []frame, carry map[string]payload, codes map[string][]declRef) string {
	type pair struct {
		n       int64
		payload string
	}
	enum, isBool := m.discriminantBase(u.Discriminant.Type, sc)
	var ps []pair
	seen := map[int64]bool{}
	for _, a := range u.Arms {
		payload := m.digestField(a.Field, sc, stack, carry, codes)
		for _, x := range a.Labels {
			n, ok := m.digestLabel(x, sc, enum, isBool)
			if !ok {
				continue // recorded as a problem
			}
			if seen[n] {
				m.problem("union label %q repeats the value %d", x, n)
			}
			seen[n] = true
			ps = append(ps, pair{n, payload})
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].n < ps[j].n })
	p := make([]string, 0, len(ps)+1)
	for _, x := range ps {
		p = append(p, strconv.FormatInt(x.n, 10)+"=>"+x.payload)
	}
	if u.Default != nil {
		p = append(p, "default=>"+m.digestField(*u.Default, sc, stack, carry, codes))
	}
	return "union(" + m.digestType(u.Discriminant.Type, sc, stack) + ";" + strings.Join(p, ",") + ")"
}

// digestLabel evaluates a union case label. The label is looked up in the
// discriminant enum before anything else, so a constant of the same name
// elsewhere cannot capture it. Otherwise it is followed through constant
// aliases by labelTerminal, each hop resolved where it is declared, and must
// end at a case of the discriminant enum, at TRUE or FALSE for a bool
// discriminant, or at an integer literal. Ending at a member of any other
// enum, or at an enum member under a non-enum discriminant, is a problem.
func (m *Model) digestLabel(raw string, sc scope, enum *Enum, isBool bool) (int64, bool) {
	caseValue := func(v string) (int64, bool) {
		n, ok := m.digestInt(enum.Namespace, v)
		if !ok {
			m.problem("union label %q does not evaluate to an integer", raw)
		}
		return n, ok
	}
	if enum != nil {
		if v, present := enum.Cases[raw]; present {
			return caseValue(v)
		}
	}
	term, member, ok := m.labelTerminal(sc.ns, raw, enum, isBool)
	if !ok {
		return 0, false
	}
	switch {
	case member != nil:
		if enum != nil && member.enum == enum {
			return caseValue(member.value)
		}
		m.problem("union label %q names %s, which is not a case of its discriminant enum", raw, member.id)
		return 0, false
	case isBool && term == "TRUE":
		return 1, true
	case isBool && term == "FALSE":
		return 0, true
	case enum != nil:
		if v, present := enum.Cases[term]; present {
			return caseValue(v)
		}
	}
	n, ok := parseXDRInt(term)
	if !ok {
		if enum != nil {
			m.problem("union label %q is not a case of its discriminant enum", raw)
		} else {
			m.problem("union label %q does not evaluate to an integer", raw)
		}
	}
	return n, ok
}

// discriminantBase follows a union's discriminant through typedefs of plain
// (non-array, non-optional) types and reports the enum it ends at, named or
// inline, or whether it ends at bool, so labels are read the same way through
// any alias. A typedef cycle stops at the first typedef seen twice; a finite
// chain of any length is followed to its end.
func (m *Model) discriminantBase(t TypeSpec, sc scope) (*Enum, bool) {
	seen := map[declRef]bool{}
	for {
		if t.Pointer || t.Suffix != "" {
			return nil, false
		}
		if t.Inline != nil {
			if e, ok := t.Inline.(*Enum); ok {
				return inlineEnum(e, sc), false
			}
			return nil, false
		}
		if t.Base == "bool" {
			return nil, true
		}
		if isPrimitive(t.Base) {
			return nil, false
		}
		r, ok := m.resolveType(sc, t.Base)
		if !ok || seen[r] {
			// A cycle is reported by digestType as a typedef-only cycle.
			return nil, false
		}
		seen[r] = true
		switch r.kind {
		case kindEnum:
			return m.Enums[r.key], false
		case kindTypedef:
			t, sc = m.Typedefs[r.key].Type, m.declScope(r)
		default:
			return nil, false
		}
	}
}

// procShape is the digest-mode canonical form of a procedure's argument and
// result types, written in namespace ns. Arguments are joined in declaration
// order.
func (m *Model) procShape(p Proc, ns string) (args string, ret string) {
	sc := scope{ns, p.Origin.Path}
	a := make([]string, len(p.Args))
	for i, x := range p.Args {
		a[i] = m.digestType(x, sc, nil)
	}
	return strings.Join(a, ","), m.digestType(p.Ret, sc, nil)
}

// declShape is the digest-mode canonical form of the declaration with
// qualified name key. A key with more than one declaration is a problem; use
// declRefShapeChecked to name one.
func (m *Model) declShape(key string) string {
	c := m.declsNamed(key)
	if len(c) != 1 {
		m.problem("%q names %d declarations", key, len(c))
		return ""
	}
	return m.digestDecl(c[0], nil)
}

// procShapeChecked is procShape, failing instead of embedding a name or raw
// text the digest view could not reduce.
func (m *Model) procShapeChecked(p Proc, ns string) (args, ret string, err error) {
	m.problems = nil
	args, ret = m.procShape(p, ns)
	return args, ret, m.takeProblems()
}

// declShapeChecked is declShape with the same guarantee.
func (m *Model) declShapeChecked(key string) (string, error) {
	m.problems = nil
	s := m.declShape(key)
	return s, m.takeProblems()
}

// declRefShapeChecked is declShapeChecked for one declaration of a name.
func (m *Model) declRefShapeChecked(r declRef) (string, error) {
	m.problems = nil
	s := m.digestDecl(r, nil)
	return s, m.takeProblems()
}
func (m *Model) procWireSignature(p Proc, ns string) string {
	a := make([]string, len(p.Args))
	for i, x := range p.Args {
		a[i] = m.wireType(x, ns, map[string]bool{})
	}
	return m.wireType(p.Ret, ns, map[string]bool{}) + "(" + strings.Join(a, ",") + ")"
}
func (m *Model) resolvedProcSignature(p Proc, ns string) string {
	a := make([]string, len(p.Args))
	for i, x := range p.Args {
		a[i] = m.wireType(x, ns, map[string]bool{})
	}
	return fmt.Sprintf("%s %s(%s)", m.wireType(p.Ret, ns, map[string]bool{}), p.Name, strings.Join(a, ", "))
}
