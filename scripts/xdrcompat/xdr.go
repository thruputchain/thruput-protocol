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

type Version struct {
	Name, Namespace string
	Number          int
	Procs           map[int]Proc
	Origin          Origin
}
type Program struct {
	Name, Namespace string
	Number          uint32
	Versions        map[int]*Version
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
	vs := map[int]*Version{}
	for p.c.peek(0) != "" && p.c.peek(0) != "}" {
		if !p.c.accept("version") {
			failf("expected version in program %s, got %q", n, p.c.peek(0))
		}
		vn := p.c.next()
		p.c.expect("{")
		ps := map[int]Proc{}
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
			num := parseInt(parseValue(p.c, ";"))
			p.c.accept(";")
			if _, ok := ps[num]; ok {
				failf("duplicate procedure number %d in %s.%s", num, n, vn)
			}
			ps[num] = Proc{pn, ret, args, p.origin}
		}
		p.c.expect("}")
		p.c.expect("=")
		vnum := parseInt(parseValue(p.c, ";"))
		p.c.accept(";")
		if _, ok := vs[vnum]; ok {
			failf("duplicate version number %d in program %s", vnum, n)
		}
		vs[vnum] = &Version{vn, ns, vnum, ps, p.origin}
	}
	p.c.expect("}")
	p.c.expect("=")
	pnum := parseProgramNumber(parseValue(p.c, ";"))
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

// parseProgramNumber parses an RPC program number, which is a uint32 on the
// wire, so the value is the same on every build whatever the width of int.
// Like parseInt, a 0x prefix is hex and anything else is decimal.
func parseProgramNumber(t string) uint32 {
	s, base := strings.ReplaceAll(t, "'", ""), 10
	if strings.HasPrefix(strings.ToLower(s), "0x") {
		s, base = s[2:], 16
	}
	n, err := strconv.ParseUint(s, base, 32)
	if err != nil {
		failf("bad program number %q: want an unsigned 32-bit integer", t)
	}
	return uint32(n)
}
func parseInt(t string) int {
	t = strings.ReplaceAll(t, "'", "")
	if strings.HasPrefix(strings.ToLower(t), "0x") {
		n, e := strconv.ParseInt(t[2:], 16, 64)
		if e != nil {
			failf("bad hex number %q", t)
		}
		return int(n)
	}
	n, e := strconv.Atoi(t)
	if e != nil {
		failf("bad number %q", t)
	}
	return n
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

// shapeMode selects how much of a declaration the canonical form keeps.
type shapeMode int

const (
	// shapeCompat is the compatibility checker's view: an enum is one 32-bit
	// integer and a recursive reference carries the type's key.
	shapeCompat shapeMode = iota
	// shapeDigest is the digest view: names never appear, an enum lists its
	// numeric case values, and a recursive reference is a depth index.
	shapeDigest
)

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
	return m.shapeType(t, ns, sortedKeys(seen), shapeCompat)
}
func (m *Model) wireDecl(k string, seen map[string]bool) string {
	return m.shapeDecl(k, sortedKeys(seen), shapeCompat)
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

// shapeType and shapeDecl carry the declaration stack as a slice so digest
// mode can name a recursive reference by depth rather than by type name.
func (m *Model) shapeType(t TypeSpec, ns string, stack []string, mode shapeMode) string {
	b := t.Base
	switch k, ok := m.lookup(ns, b); {
	case t.Inline != nil && mode == shapeDigest:
		b = m.shapeInline(t.Inline, ns, stack)
	case ok && m.hasType(k):
		b = m.shapeDecl(k, stack, mode)
	case mode == shapeDigest && !isPrimitive(b):
		m.problem("type %q does not resolve to one declaration (referenced from namespace %q)", b, ns)
	}
	if t.Pointer {
		b = "optional(" + b + ")"
	}
	if t.Suffix != "" {
		kind, bound := suffixParts(t.Suffix)
		if bound != "" {
			if mode == shapeDigest {
				n, ok := m.constInt(ns, bound)
				if !ok {
					m.problem("bound %q does not evaluate to an integer", bound)
				}
				bound = strconv.FormatInt(n, 10)
			} else {
				bound = m.numeric(ns, bound)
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

// shapeInline renders an anonymous struct, union or enum. It occupies one
// frame of the declaration stack so recursive depth stays consistent.
func (m *Model) shapeInline(d any, ns string, stack []string) string {
	n := append(append([]string(nil), stack...), "")
	switch d := d.(type) {
	case *Struct:
		c := *d
		c.Namespace = ns
		return m.shapeStruct(&c, n)
	case *Union:
		c := *d
		c.Namespace = ns
		return m.shapeUnion(&c, n, shapeDigest)
	case *Enum:
		c := *d
		c.Namespace = ns
		return m.shapeEnum(&c)
	}
	m.problem("unknown inline declaration %T", d)
	return ""
}
func (m *Model) shapeStruct(d *Struct, stack []string) string {
	p := make([]string, len(d.Fields))
	for i, f := range d.Fields {
		p[i] = m.shapeType(f.Type, d.Namespace, stack, shapeDigest)
	}
	return "struct(" + strings.Join(p, ",") + ")"
}
func (m *Model) shapeEnum(d *Enum) string {
	return "enum(" + strings.Join(m.enumValues(d), ",") + ")"
}
func (m *Model) shapeDecl(k string, stack []string, mode shapeMode) string {
	if mode == shapeDigest {
		if s, done := m.digestBackReference(k, stack); done {
			return s
		}
	} else {
		for _, x := range stack {
			if x == k {
				return "recursive(" + k + ")"
			}
		}
	}
	n := append(append([]string(nil), stack...), k)
	if d := m.Typedefs[k]; d != nil {
		return m.shapeType(d.Type, d.Namespace, n, mode)
	}
	if d := m.Structs[k]; d != nil {
		if mode == shapeDigest {
			return m.shapeStruct(d, n)
		}
		p := make([]string, len(d.Fields))
		for i, f := range d.Fields {
			p[i] = m.shapeType(f.Type, d.Namespace, n, mode)
		}
		return "struct(" + strings.Join(p, ",") + ")"
	}
	if d := m.Enums[k]; d != nil {
		// Every XDR enum is one 32-bit integer. In compat mode its cases
		// constrain valid values (checked separately by R4) but add no bytes.
		if mode == shapeCompat {
			return "enum"
		}
		return m.shapeEnum(d)
	}
	if d := m.Unions[k]; d != nil {
		return m.shapeUnion(d, n, mode)
	}
	return k
}

// digestBackReference decides whether a reference to k on the declaration
// stack is recursive in the digest view.
//
// Only struct and union frames (named or inline) emit a node, so only they
// are targets, and recursive#k counts only them: k is the number of struct and
// union nodes between the reference and the node it repeats. A typedef emits
// no node of its own; one already on the stack is expanded again, which
// reaches the struct or union that closes the cycle. A cycle made of typedefs
// alone has no such node and is a digest problem.
func (m *Model) digestBackReference(k string, stack []string) (string, bool) {
	structural := func(x string) bool { return m.Typedefs[x] == nil }
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] != k {
			continue
		}
		depth := 0
		for _, x := range stack[i+1:] {
			if structural(x) {
				depth++
			}
		}
		if structural(k) {
			return "recursive#" + strconv.Itoa(depth), true
		}
		if depth == 0 {
			m.problem("typedef %q is recursive without an enclosing struct or union", k)
			return "recursive", true
		}
		return "", false
	}
	return "", false
}

// enumValues lists an enum's case values sorted numerically. A value that
// does not evaluate is a digest problem; it sorts last, as text, so the
// compat-adjacent callers still get a stable answer.
func (m *Model) enumValues(e *Enum) []string {
	type val struct {
		n  int64
		ok bool
		s  string
	}
	vs := make([]val, 0, len(e.Cases))
	for _, raw := range e.Cases {
		n, ok := m.constInt(e.Namespace, raw)
		s := m.constValue(e.Namespace, raw)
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
func (m *Model) shapeUnion(u *Union, stack []string, mode shapeMode) string {
	if mode == shapeDigest {
		return m.shapeUnionDigest(u, stack)
	}
	var p []string
	for _, a := range u.Arms {
		l := make([]string, len(a.Labels))
		for i, x := range a.Labels {
			l[i] = m.unionLabelValue(u, x, mode)
		}
		sort.Strings(l)
		p = append(p, strings.Join(l, "|")+"=>"+m.shapeType(a.Field.Type, u.Namespace, stack, mode))
	}
	if u.Default != nil {
		p = append(p, "default=>"+m.shapeType(u.Default.Type, u.Namespace, stack, mode))
	}
	sort.Strings(p)
	return "union(" + m.shapeType(u.Discriminant.Type, u.Namespace, stack, mode) + ";" + strings.Join(p, ",") + ")"
}

// shapeUnionDigest renders a union as one label=>payload pair per label, so
// `case A: case B: void;` and separate `case A: void; case B: void;` arms,
// which encode identically, have one shape. Pairs sort by label value, with
// default last; a label value that appears twice is a digest problem.
func (m *Model) shapeUnionDigest(u *Union, stack []string) string {
	type pair struct {
		n       int64
		payload string
	}
	var ps []pair
	seen := map[int64]bool{}
	for _, a := range u.Arms {
		payload := m.shapeType(a.Field.Type, u.Namespace, stack, shapeDigest)
		for _, x := range a.Labels {
			l := m.unionLabelValue(u, x, shapeDigest)
			n, err := strconv.ParseInt(l, 10, 64)
			if err != nil {
				continue // already recorded as a problem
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
		p = append(p, "default=>"+m.shapeType(u.Default.Type, u.Namespace, stack, shapeDigest))
	}
	return "union(" + m.shapeType(u.Discriminant.Type, u.Namespace, stack, shapeDigest) + ";" + strings.Join(p, ",") + ")"
}
func (m *Model) unionLabelValue(u *Union, value string, mode shapeMode) string {
	raw := value
	value = m.constValue(u.Namespace, value)
	var enum *Enum
	if mode == shapeDigest {
		var isBool bool
		enum, isBool = m.discriminantBase(u)
		if isBool {
			switch value {
			case "TRUE":
				return "1"
			case "FALSE":
				return "0"
			}
		}
	} else if key, ok := m.lookup(u.Namespace, u.Discriminant.Type.Base); ok {
		enum = m.Enums[key]
	}
	if enum != nil {
		if enumValue, present := enum.Cases[value]; present {
			return m.labelNumber(enum.Namespace, enumValue, raw, mode)
		}
		if mode == shapeDigest {
			if n, ok := m.constInt(u.Namespace, value); ok {
				return strconv.FormatInt(n, 10)
			}
			m.problem("union label %q is not a case of its discriminant enum", raw)
			return value
		}
	}
	return m.labelNumber(u.Namespace, value, raw, mode)
}

// discriminantBase follows a union's discriminant through typedefs of plain
// (non-array, non-optional) types and reports the enum it ends at, or whether
// it ends at bool, so labels are read the same way through any alias.
func (m *Model) discriminantBase(u *Union) (*Enum, bool) {
	t, ns := u.Discriminant.Type, u.Namespace
	for depth := 0; depth < 32; depth++ {
		if t.Pointer || t.Suffix != "" || t.Inline != nil {
			return nil, false
		}
		if t.Base == "bool" {
			return nil, true
		}
		key, ok := m.lookup(ns, t.Base)
		if !ok {
			return nil, false
		}
		if e := m.Enums[key]; e != nil {
			return e, false
		}
		d := m.Typedefs[key]
		if d == nil {
			return nil, false
		}
		t, ns = d.Type, d.Namespace
	}
	return nil, false
}
func (m *Model) labelNumber(ns, v, raw string, mode shapeMode) string {
	if mode == shapeDigest {
		n, ok := m.constInt(ns, v)
		if !ok {
			m.problem("union label %q does not evaluate to an integer", raw)
			return v
		}
		return strconv.FormatInt(n, 10)
	}
	return m.numeric(ns, v)
}

// procShape is the digest-mode canonical form of a procedure's argument and
// result types. Arguments are joined in declaration order.
func (m *Model) procShape(p Proc, ns string) (args string, ret string) {
	a := make([]string, len(p.Args))
	for i, x := range p.Args {
		a[i] = m.shapeType(x, ns, nil, shapeDigest)
	}
	return strings.Join(a, ","), m.shapeType(p.Ret, ns, nil, shapeDigest)
}

// declShape is the digest-mode canonical form of the declaration keyed key.
func (m *Model) declShape(key string) string {
	return m.shapeDecl(key, nil, shapeDigest)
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
