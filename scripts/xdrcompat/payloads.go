package main

import (
	"fmt"
	"sort"
	"strings"
)

// payloadsFile lists the opaque fields and syscall spans whose bytes are the
// XDR of a declared type. Their own shape is only bytes, so without the list a
// change to the carried type would leave every digest that reaches them
// unchanged while the receiver could no longer decode what it is sent.
const payloadsFile = "digest-annotations.txt"

// payload says what a listed opaque field or span carries: the XDR of inner,
// once (one) or several encodings back to back (many).
type payload struct {
	inner declRef
	many  bool
}

func (p payload) multiplicity() string {
	if p.many {
		return "many"
	}
	return "one"
}

type argumentKey struct{ syscall, arg string }

type argumentAnnotation struct {
	carried *payload
	codes   []declRef
}

// carrying renders the type a listed field or span carries, appended to its
// own shape. stack is the enclosing declaration stack, so a carried type that
// reaches back to an enclosing struct or union is a recursive reference.
func (m *Model) carrying(p payload, stack []frame) string {
	return "carrying(" + p.multiplicity() + "," + m.digestDecl(p.inner, stack) + ")"
}

// loadPayloads records XDR annotations and returns syscall argument
// annotations, which syscallsDigest checks against syscalls.yaml. Every field
// entry is checked here, whether or not a digest reaches it.
func loadPayloads(m *Model, src []byte) (map[argumentKey]argumentAnnotation, error) {
	m.carriers = map[declRef]map[string]payload{}
	m.bitsets = map[declRef]declRef{}
	m.codes = map[declRef]map[string][]declRef{}
	arguments := map[argumentKey]argumentAnnotation{}
	// claimed maps each listed struct or union field to the entry that lists
	// it, so one field cannot be listed both directly and through a typedef.
	claimed := map[declRef]map[string]string{}
	for i, line := range strings.Split(string(src), "\n") {
		if j := strings.Index(line, "#"); j >= 0 {
			line = line[:j]
		}
		w := strings.Fields(line)
		if len(w) == 0 {
			continue
		}
		where := fmt.Sprintf("%s:%d", payloadsFile, i+1)
		if w[0] == "bitset" && len(w) == 3 {
			if err := m.addBitset(w[1], w[2]); err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			continue
		}
		isCodes := w[0] == "codes" && len(w) >= 3
		if !isCodes && ((w[0] != "field" && w[0] != "span") || len(w) != 4) {
			return nil, fmt.Errorf("%s: want `field <Owner>.<field> <InnerType> one|many`, `span <Syscall>.<argument> <InnerType> one|many`, `bitset <Typedef> <FlagEnum>` or `codes <Owner>.<field> <Enum> [<Enum> ...]`, got %q", where, strings.TrimSpace(line))
		}
		dot := strings.LastIndex(w[1], ".")
		if dot <= 0 || dot == len(w[1])-1 {
			return nil, fmt.Errorf("%s: %q is not <name>.<member>", where, w[1])
		}
		owner, member := w[1][:dot], w[1][dot+1:]
		if isCodes && strings.HasPrefix(owner, "syscall:") {
			key := argumentKey{strings.TrimPrefix(owner, "syscall:"), member}
			if _, dup := arguments[key]; dup {
				return nil, fmt.Errorf("%s: duplicate entry for %s", where, w[1])
			}
			refs, err := m.codeEnums(w[2:])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			arguments[key] = argumentAnnotation{codes: refs}
			continue
		}
		if isCodes {
			if err := m.addFieldCodes(owner, member, w[2:]); err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			continue
		}
		var p payload
		switch w[3] {
		case "one":
		case "many":
			p.many = true
		default:
			return nil, fmt.Errorf("%s: multiplicity %q is not one or many", where, w[3])
		}
		inner := m.declsNamed(w[2])
		if len(inner) != 1 {
			return nil, fmt.Errorf("%s: inner type %q names %d declarations, want 1", where, w[2], len(inner))
		}
		p.inner = inner[0]
		if w[0] == "span" {
			k := argumentKey{owner, member}
			if _, dup := arguments[k]; dup {
				return nil, fmt.Errorf("%s: duplicate entry for span %s", where, w[1])
			}
			arguments[k] = argumentAnnotation{carried: &p}
			continue
		}
		if err := m.addFieldPayload(owner, member, p, claimed); err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
	}
	return arguments, nil
}

// bitsetBases are the built-in integers a bitset typedef may name.
var bitsetBases = map[string]bool{"int": true, "unsigned int": true, "hyper": true, "unsigned hyper": true}

// addBitset records that the integer typedef named set holds a bitset of the
// values of the enum named flags. Both must name exactly one declaration of
// that kind; the mapping is declared, never inferred from names.
func (m *Model) addBitset(set, flags string) error {
	s := m.declsNamed(set)
	if len(s) != 1 || s[0].kind != kindTypedef {
		return fmt.Errorf("bitset %q must name one typedef, names %d declarations", set, len(s))
	}
	t := m.Typedefs[s[0].key].Type
	if t.Pointer || t.Suffix != "" || t.Inline != nil || !bitsetBases[canonicalScalar(t.Base)] {
		return fmt.Errorf("bitset %q is not a typedef of a built-in integer", set)
	}
	e := m.declsNamed(flags)
	if len(e) != 1 || e[0].kind != kindEnum {
		return fmt.Errorf("flag enum %q of bitset %q must name one enum", flags, set)
	}
	if _, dup := m.bitsets[s[0]]; dup {
		return fmt.Errorf("duplicate entry for bitset %s", set)
	}
	m.bitsets[s[0]] = e[0]
	return nil
}

// addFieldCodes records that the integer field member of the struct or union
// named owner holds a case of one of the enums named enums. The mapping is
// declared, never inferred from names or comments.
func (m *Model) addFieldCodes(owner, member string, enums []string) error {
	decls := m.declsNamed(owner)
	if len(decls) != 1 || (decls[0].kind != kindStruct && decls[0].kind != kindUnion) {
		return fmt.Errorf("codes owner %q must name one struct or union, names %d declarations", owner, len(decls))
	}
	r := decls[0]
	fields, sc := m.fieldsNamed(r, member)
	if len(fields) == 0 {
		return fmt.Errorf("%s has no field %q", owner, member)
	}
	for _, f := range fields {
		if !m.isInteger(f.Type, sc, map[declRef]bool{}) {
			return fmt.Errorf("field %s.%s is not an integer", owner, member)
		}
	}
	if _, dup := m.codes[r][member]; dup {
		return fmt.Errorf("duplicate codes entry for field %s.%s", owner, member)
	}
	refs, err := m.codeEnums(enums)
	if err != nil {
		return err
	}
	if m.codes[r] == nil {
		m.codes[r] = map[string][]declRef{}
	}
	m.codes[r][member] = refs
	return nil
}

func (m *Model) codeEnums(enums []string) ([]declRef, error) {
	var refs []declRef
	for _, name := range enums {
		e := m.declsNamed(name)
		if len(e) != 1 || e[0].kind != kindEnum {
			return nil, fmt.Errorf("code enum %q must name one enum", name)
		}
		for _, prev := range refs {
			if prev == e[0] {
				return nil, fmt.Errorf("code enum %q is listed twice", name)
			}
		}
		refs = append(refs, e[0])
	}
	return refs, nil
}

// codesShape renders the values an integer field may hold: the shapes of its
// code enums, sorted as text so the order they are listed in is free.
func (m *Model) codesShape(enums []declRef) string {
	shapes := make([]string, len(enums))
	for i, e := range enums {
		shapes[i] = m.shapeEnum(m.Enums[e.key])
	}
	sort.Strings(shapes)
	return "codes(" + strings.Join(shapes, ",") + ")"
}

// addFieldPayload records that field member of owner carries p. owner is a
// struct, a union, or a typedef that names one directly; a typedef entry
// applies only where the struct or union is reached through that typedef,
// which is how one generic container (ParallelBatch) carries different types
// under different names.
func (m *Model) addFieldPayload(owner, member string, p payload, claimed map[declRef]map[string]string) error {
	decls := m.declsNamed(owner)
	if len(decls) != 1 {
		return fmt.Errorf("owner %q names %d declarations, want 1", owner, len(decls))
	}
	r := decls[0]
	target := r
	switch r.kind {
	case kindStruct, kindUnion:
	case kindTypedef:
		t, ok := m.typedefTarget(r)
		if !ok {
			return fmt.Errorf("owner %q is a typedef that does not name a struct or union directly", owner)
		}
		target = t
	default:
		return fmt.Errorf("owner %q is not a struct, union or typedef of one", owner)
	}
	fields, sc := m.fieldsNamed(target, member)
	if len(fields) == 0 {
		return fmt.Errorf("%s has no field %q", owner, member)
	}
	for _, f := range fields {
		if !m.isOpaque(f.Type, sc, map[declRef]bool{}) {
			return fmt.Errorf("field %s.%s is not opaque", owner, member)
		}
	}
	if _, dup := m.carriers[r][member]; dup {
		return fmt.Errorf("duplicate entry for field %s.%s", owner, member)
	}
	// Two typedefs of one struct may each say what the struct's field
	// carries under their name, but a direct entry for the struct would then
	// say two things about the same bytes.
	if claimed[target] == nil {
		claimed[target] = map[string]string{}
	}
	if prev, ok := claimed[target][member]; ok && (prev == target.key || r == target) {
		return fmt.Errorf("field %s.%s is listed both as %s.%s and as %s.%s", target.key, member, prev, member, owner, member)
	}
	if r == target || claimed[target][member] == "" {
		claimed[target][member] = owner
	}
	if m.carriers[r] == nil {
		m.carriers[r] = map[string]payload{}
	}
	m.carriers[r][member] = p
	return nil
}

// typedefTarget is the struct or union a typedef names with no pointer,
// array or inline body in between.
func (m *Model) typedefTarget(r declRef) (declRef, bool) {
	d := m.Typedefs[r.key]
	if d.Type.Pointer || d.Type.Suffix != "" || d.Type.Inline != nil || isPrimitive(d.Type.Base) {
		return declRef{}, false
	}
	m.problems = nil
	t, ok := m.resolveType(m.declScope(r), d.Type.Base)
	if m.takeProblems() != nil || !ok || (t.kind != kindStruct && t.kind != kindUnion) {
		return declRef{}, false
	}
	return t, true
}

// fieldsNamed lists the fields of a struct, or the arms (and default) of a
// union, named member, with the scope their types are written in.
func (m *Model) fieldsNamed(r declRef, member string) ([]Field, scope) {
	var out []Field
	if r.kind == kindStruct {
		for _, f := range m.Structs[r.key].Fields {
			if f.Name == member {
				out = append(out, f)
			}
		}
		return out, m.declScope(r)
	}
	u := m.Unions[r.key]
	for _, a := range u.Arms {
		if a.Field.Name == member {
			out = append(out, a.Field)
		}
	}
	if u.Default != nil && u.Default.Name == member {
		out = append(out, *u.Default)
	}
	return out, m.declScope(r)
}

// isOpaque reports whether t is opaque bytes, directly or through typedefs,
// possibly inside arrays or an optional (each element then carries the
// payload).
func (m *Model) isOpaque(t TypeSpec, sc scope, seen map[declRef]bool) bool {
	if t.Inline != nil {
		return false
	}
	if t.Base == "opaque" {
		return true
	}
	if isPrimitive(t.Base) {
		return false
	}
	m.problems = nil
	r, ok := m.resolveType(sc, t.Base)
	if m.takeProblems() != nil || !ok || r.kind != kindTypedef || seen[r] {
		return false
	}
	seen[r] = true
	return m.isOpaque(m.Typedefs[r.key].Type, m.declScope(r), seen)
}

// isInteger reports whether t is a built-in integer, directly or through
// typedefs, possibly inside arrays or an optional (each element then holds a
// code).
func (m *Model) isInteger(t TypeSpec, sc scope, seen map[declRef]bool) bool {
	if t.Inline != nil {
		return false
	}
	if isPrimitive(t.Base) {
		return bitsetBases[canonicalScalar(t.Base)]
	}
	m.problems = nil
	r, ok := m.resolveType(sc, t.Base)
	if m.takeProblems() != nil || !ok || r.kind != kindTypedef || seen[r] {
		return false
	}
	seen[r] = true
	return m.isInteger(m.Typedefs[r.key].Type, m.declScope(r), seen)
}

func sortedArgumentKeys(m map[argumentKey]argumentAnnotation) []argumentKey {
	out := make([]argumentKey, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].syscall != out[j].syscall {
			return out[i].syscall < out[j].syscall
		}
		return out[i].arg < out[j].arg
	})
	return out
}

// payloadSpecialization is a canonical text form of the payload entries a
// typedef applies to the struct or union it names, used only to tell stack
// frames apart. Each (declaration, specialization) pair is one frame, and both
// sets are finite, so digest generation still terminates.
func payloadSpecialization(via map[string]payload) string {
	if len(via) == 0 {
		return ""
	}
	fields := make([]string, 0, len(via))
	for f := range via {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	var b strings.Builder
	for _, f := range fields {
		p := via[f]
		fmt.Fprintf(&b, "%s=%s:%d:%s;", f, p.multiplicity(), p.inner.kind, p.inner.key)
	}
	return b.String()
}
