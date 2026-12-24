package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The U rules: on the untrusted surface every `<>` has a bound and no type is
// recursive, and what a peer sends decodes only as untrusted (README.md,
// "Untrusted surface").

// wireLimitsFile names the programs only trusted daemons call, the types
// decoded outside any procedure, and the declarations exempted on purpose.
const wireLimitsFile = "wire-limits.txt"

// WireLimits is a parsed wire-limits.txt. Every directive carries a reason.
type WireLimits struct {
	Trusted   map[uint32]string // program number -> reason
	TrustedAt map[string]string // procedure argument or result -> reason
	Roots     map[string]string // qualified type -> reason
	Peers     map[string]string // program version or qualified type -> reason
	Unbounded map[string]string // declaration (see wireSurface) -> reason
	Recursive map[string]string // qualified type -> reason
}

func newWireLimits() *WireLimits {
	return &WireLimits{Trusted: map[uint32]string{}, TrustedAt: map[string]string{}, Roots: map[string]string{}, Peers: map[string]string{}, Unbounded: map[string]string{}, Recursive: map[string]string{}}
}

// procedureSlot matches the name of one procedure's argument or result, as
// U1 findings print it: <program>.<version>.<procedure>.arg<N> or .result.
var procedureSlot = regexp.MustCompile(`^[A-Za-z_][\w.]*\.[A-Za-z_]\w*\.[A-Za-z_]\w*\.(result|arg[1-9][0-9]*)$`)

// ParseWireLimits parses wire-limits.txt: one `<directive> <name> # <reason>`
// per line. A directive without a reason is an error: an exemption nobody can
// explain is one nobody can retire.
func ParseWireLimits(text string) (*WireLimits, error) {
	l := newWireLimits()
	for i, raw := range strings.Split(text, "\n") {
		line, reason, _ := strings.Cut(raw, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		where := fmt.Sprintf("%s:%d", wireLimitsFile, i+1)
		if len(fields) != 2 {
			return nil, fmt.Errorf("%s: want `<directive> <name> # <reason>`, got %q", where, strings.TrimSpace(raw))
		}
		directive, name := fields[0], fields[1]
		reason = strings.TrimSpace(reason)
		if reason == "" {
			return nil, fmt.Errorf("%s: `%s %s` needs a `# <reason>`", where, directive, name)
		}
		var dup bool
		switch directive {
		case "trusted":
			if procedureSlot.MatchString(name) {
				_, dup = l.TrustedAt[name]
				l.TrustedAt[name] = reason
				break
			}
			n, err := parseNumber(name)
			if err != nil {
				return nil, fmt.Errorf("%s: bad program number or procedure argument or result %q", where, name)
			}
			_, dup = l.Trusted[n]
			l.Trusted[n] = reason
		case "root":
			_, dup = l.Roots[name]
			l.Roots[name] = reason
		case "peer":
			_, dup = l.Peers[name]
			l.Peers[name] = reason
		case "unbounded":
			_, dup = l.Unbounded[name]
			l.Unbounded[name] = reason
		case "recursive":
			_, dup = l.Recursive[name]
			l.Recursive[name] = reason
		default:
			return nil, fmt.Errorf("%s: unknown directive %q (want trusted, root, peer, unbounded or recursive)", where, directive)
		}
		if dup {
			return nil, fmt.Errorf("%s: duplicate `%s %s`", where, directive, name)
		}
	}
	return l, nil
}

func loadWireLimitsAt(repo, ref string) (*WireLimits, bool, error) {
	listing, err := gitOutput(repo, "ls-tree", "--name-only", ref, "--", wireLimitsFile)
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(listing) == "" {
		return newWireLimits(), false, nil
	}
	text, err := gitOutput(repo, "show", ref+":"+wireLimitsFile)
	if err != nil {
		return nil, false, err
	}
	l, err := ParseWireLimits(text)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", ref, err)
	}
	return l, true, nil
}

// LoadWireLimits reads wire-limits.txt from both revisions, with git, never
// from the working directory. enforced reports whether the base has it:
// until it does, the U rules are advisory.
func LoadWireLimits(repo, base, head string) (b, h *WireLimits, enforced bool, err error) {
	b, enforced, err = loadWireLimitsAt(repo, base)
	if err != nil {
		return nil, nil, false, err
	}
	h, _, err = loadWireLimitsAt(repo, head)
	if err != nil {
		return nil, nil, false, err
	}
	return b, h, enforced, nil
}

// effectiveLimits returns the limits in force: exemptions both revisions
// list, roots and peers either lists, or the head's file before the base has one.
func effectiveLimits(base, head *WireLimits, enforced bool) *WireLimits {
	if !enforced {
		return head
	}
	e := newWireLimits()
	for n, r := range head.Trusted {
		if _, ok := base.Trusted[n]; ok {
			e.Trusted[n] = r
		}
	}
	for k, r := range head.TrustedAt {
		if _, ok := base.TrustedAt[k]; ok {
			e.TrustedAt[k] = r
		}
	}
	for k, r := range head.Unbounded {
		if _, ok := base.Unbounded[k]; ok {
			e.Unbounded[k] = r
		}
	}
	for k, r := range head.Recursive {
		if _, ok := base.Recursive[k]; ok {
			e.Recursive[k] = r
		}
	}
	for k, r := range base.Roots {
		e.Roots[k] = r
	}
	for k, r := range head.Roots {
		e.Roots[k] = r
	}
	for k, r := range base.Peers {
		e.Peers[k] = r
	}
	for k, r := range head.Peers {
		e.Peers[k] = r
	}
	return e
}

// wireSite is an unbounded variable-length declaration on the surface.
type wireSite struct {
	decl   string // as declared, e.g. "opaque<>"
	origin string
	root   string // how untrusted input reaches it
}

// wireSurface holds the types untrusted input reaches, the unbounded
// declarations among them, and the references between them.
type wireSurface struct {
	m      *Model
	sites  map[string]wireSite
	reach  map[string]string // reachable type -> how untrusted input reaches it
	origin map[string]string // reachable type -> source path
	edges  map[string]map[string]bool
}

// surfaceOf computes the surface of m under l, and the roots in l that name
// no type in m.
func surfaceOf(m *Model, l *WireLimits) (*wireSurface, []string) {
	s := &wireSurface{m: m, sites: map[string]wireSite{}, reach: map[string]string{}, origin: map[string]string{}, edges: map[string]map[string]bool{}}
	for _, pk := range sortedKeys(m.Programs) {
		p := m.Programs[pk]
		if _, ok := l.Trusted[uint32(p.Number)]; ok {
			continue
		}
		for _, vn := range sortedIntKeys(p.Versions) {
			v := p.Versions[vn]
			for _, pn := range sortedIntKeys(v.Procs) {
				pr := v.Procs[pn]
				root := fmt.Sprintf("program %s (0x%x) procedure %s", p.Name, p.Number, pr.Name)
				at := pk + "." + v.Name + "." + pr.Name
				if _, ok := l.TrustedAt[at+".result"]; !ok {
					s.spec(p.Namespace, pr.Ret, at+".result", "", root, pr.Origin.Path)
				}
				for i, a := range pr.Args {
					slot := fmt.Sprintf("%s.arg%d", at, i+1)
					if _, ok := l.TrustedAt[slot]; !ok {
						s.spec(p.Namespace, a, slot, "", root, pr.Origin.Path)
					}
				}
			}
		}
	}
	for _, k := range sortedKeys(m.Untrusted) {
		s.visit(k, "it is marked #[rust(untrusted)]")
	}
	var unresolved []string
	for _, k := range sortedKeys(l.Roots) {
		if !m.hasType(k) {
			unresolved = append(unresolved, k)
			continue
		}
		s.visit(k, "it is a root in "+wireLimitsFile)
	}
	return s, unresolved
}

func inlineAggregate(base string) bool {
	return strings.HasPrefix(base, "struct{") || strings.HasPrefix(base, "union<") || strings.HasPrefix(base, "enum{")
}

// spec walks one declaration: at names it, from is the type declaring it ("" for
// a procedure), and origin is that type's source.
func (s *wireSurface) spec(ns string, t TypeSpec, at, from, root, origin string) {
	if t.Suffix != "" {
		if kind, bound := suffixParts(t.Suffix); kind == "<" && s.unbounded(ns, bound) {
			s.site(at, t.String(), origin, root)
		}
	}
	if inlineAggregate(t.Base) {
		// The parser keeps an inline aggregate as text. Its `<>`s belong to
		// this declaration, and the types it names are walked from here.
		w := &inlineWalker{toks: tokenize(t.Base)}
		s.inlineSpec(w, ns, at, from, root, origin, t.String())
		return
	}
	if k, ok := s.m.lookup(ns, t.Base); ok && s.m.hasType(k) {
		s.follow(from, k, root)
	}
}

// inlineWalker reads an inline aggregate as parseTypeOrInline writes it:
// `struct{T;T}`, `union<D>{L|L=>T,default=>T}` and `enum{N=V}`, where each T
// is a type with its `*` and suffix, and may itself be inline.
type inlineWalker struct {
	toks []string
	i    int
}

func (w *inlineWalker) peek(n int) string {
	if w.i+n < len(w.toks) {
		return w.toks[w.i+n]
	}
	return ""
}

func (w *inlineWalker) next() string {
	t := w.peek(0)
	if t != "" {
		w.i++
	}
	return t
}

// inlineSpec walks one type of an inline aggregate. Only type positions name
// types: case labels, enum cases and bounds are values, even when a type in
// another namespace has the same short name.
func (s *wireSurface) inlineSpec(w *inlineWalker, ns, at, from, root, origin, decl string) {
	switch w.peek(0) {
	case "":
		return
	case "struct":
		w.next()
		w.next() // {
		for w.peek(0) != "" && w.peek(0) != "}" {
			s.inlineSpec(w, ns, at, from, root, origin, decl)
			if w.peek(0) == ";" {
				w.next()
			}
		}
		w.next() // }
	case "union":
		w.next()
		w.next() // <
		s.inlineSpec(w, ns, at, from, root, origin, decl)
		w.next() // >
		w.next() // {
		for w.peek(0) != "" && w.peek(0) != "}" {
			for w.peek(0) != "" && !(w.peek(0) == "=" && w.peek(1) == ">") {
				w.next() // a label, `|` or `default`
			}
			w.next() // =
			w.next() // >
			s.inlineSpec(w, ns, at, from, root, origin, decl)
			if w.peek(0) == "," {
				w.next()
			}
		}
		w.next() // }
	case "enum":
		for w.peek(0) != "" && w.next() != "}" {
		}
	default:
		if typeWords[w.peek(0)] {
			for typeWords[w.peek(0)] {
				w.next()
			}
		} else if k, ok := s.m.lookup(ns, w.next()); ok && s.m.hasType(k) {
			s.follow(from, k, root)
		}
	}
	if w.peek(0) == "*" {
		w.next()
	}
	switch w.peek(0) {
	case "<":
		w.next()
		bound := ""
		for w.peek(0) != "" && w.peek(0) != ">" {
			bound += w.next()
		}
		w.next() // >
		if s.unbounded(ns, bound) {
			s.site(at, decl, origin, root)
		}
	case "[":
		for w.peek(0) != "" && w.next() != "]" {
		}
	}
}

func (s *wireSurface) follow(from, k, root string) {
	if from != "" {
		if s.edges[from] == nil {
			s.edges[from] = map[string]bool{}
		}
		s.edges[from][k] = true
	}
	s.visit(k, root)
}

func (s *wireSurface) site(at, decl, origin, root string) {
	if _, ok := s.sites[at]; !ok {
		s.sites[at] = wireSite{decl, origin, root}
	}
}

// unbounded reports whether a `<bound>` lets the sender choose the length: no
// bound, or one at or above XDR's 2^32-1 length limit. A bound the tool cannot
// evaluate (an expression) counts as a bound.
func (s *wireSurface) unbounded(ns, bound string) bool {
	if strings.TrimSpace(bound) == "" {
		return true
	}
	v := strings.ReplaceAll(s.m.constValue(ns, strings.TrimSpace(bound)), "'", "")
	n, err := strconv.ParseUint(v, 0, 64)
	return err == nil && n >= 0xffffffff
}

func (s *wireSurface) visit(k, root string) {
	if _, ok := s.reach[k]; ok {
		return
	}
	s.reach[k] = root
	if d := s.m.Typedefs[k]; d != nil {
		s.origin[k] = d.Origin.Path
		s.spec(d.Namespace, d.Type, k, k, root, d.Origin.Path)
	}
	if d := s.m.Structs[k]; d != nil {
		s.origin[k] = d.Origin.Path
		for _, f := range d.Fields {
			s.spec(d.Namespace, f.Type, k+"."+f.Name, k, root, d.Origin.Path)
		}
	}
	if d := s.m.Unions[k]; d != nil {
		s.origin[k] = d.Origin.Path
		s.spec(d.Namespace, d.Discriminant.Type, k+"."+d.Discriminant.Name, k, root, d.Origin.Path)
		for _, a := range d.Arms {
			if a.Field.Type.Base != "void" {
				s.spec(d.Namespace, a.Field.Type, k+"."+a.Field.Name, k, root, d.Origin.Path)
			}
		}
		if d.Default != nil && d.Default.Type.Base != "void" {
			s.spec(d.Namespace, d.Default.Type, k+"."+d.Default.Name, k, root, d.Origin.Path)
		}
	}
}

// cycles lists the recursive parts of the surface: each strongly connected
// set of types with more than one member or a reference to itself, sorted.
func (s *wireSurface) cycles() [][]string {
	index, low, onStack := map[string]int{}, map[string]int{}, map[string]bool{}
	var stack []string
	var out [][]string
	var connect func(v string)
	connect = func(v string) {
		index[v], low[v] = len(index), len(index)
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range sortedKeys(s.edges[v]) {
			if _, seen := index[w]; !seen {
				connect(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var scc []string
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			scc = append(scc, w)
			if w == v {
				break
			}
		}
		if len(scc) > 1 || s.edges[v][v] {
			sort.Strings(scc)
			out = append(out, scc)
		}
	}
	for _, v := range sortedKeys(s.reach) {
		if _, seen := index[v]; !seen {
			connect(v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func (s *wireSurface) cycleOrigins(cycle []string) string {
	seen := map[string]bool{}
	var o []string
	for _, k := range cycle {
		if p := s.origin[k]; p != "" && !seen[p] {
			seen[p] = true
			o = append(o, p)
		}
	}
	sort.Strings(o)
	return strings.Join(o, ", ")
}

func (s *wireSurface) inCycle(k string) bool {
	for _, c := range s.cycles() {
		for _, x := range c {
			if x == k {
				return true
			}
		}
	}
	return false
}

// procedureSlots returns the arguments and results a `trusted` line can name:
// those of every procedure of every program l does not already trust.
func procedureSlots(m *Model, l *WireLimits) map[string]bool {
	out := map[string]bool{}
	for pk, p := range m.Programs {
		if _, ok := l.Trusted[uint32(p.Number)]; ok {
			continue
		}
		for _, v := range p.Versions {
			for _, pr := range v.Procs {
				at := pk + "." + v.Name + "." + pr.Name
				out[at+".result"] = true
				for i := range pr.Args {
					out[fmt.Sprintf("%s.arg%d", at, i+1)] = true
				}
			}
		}
	}
	return out
}

// peerSlot is an argument or result of a `peer` program version, or a type
// named by `peer` itself.
type peerSlot struct{ name, typ, origin string }

// peerSlots returns what `peer name` covers, and whether it names anything.
func peerSlots(m *Model, name string) ([]peerSlot, bool) {
	if m.hasType(name) {
		return []peerSlot{{name, name, m.typeOrigin(name)}}, true
	}
	for pk, p := range m.Programs {
		for _, v := range p.Versions {
			if pk+"."+v.Name != name {
				continue
			}
			var out []peerSlot
			add := func(at string, t TypeSpec, origin string) {
				if t.Base == "void" {
					return
				}
				k, _ := m.lookup(p.Namespace, t.Base)
				out = append(out, peerSlot{at, k, origin})
			}
			for _, n := range sortedIntKeys(v.Procs) {
				pr := v.Procs[n]
				at := name + "." + pr.Name
				for i, a := range pr.Args {
					add(fmt.Sprintf("%s.arg%d", at, i+1), a, pr.Origin.Path)
				}
				add(at+".result", pr.Ret, pr.Origin.Path)
			}
			return out, true
		}
	}
	return nil, false
}

// bareIn returns the first declaration of type k that a peer fills and that
// decodes without `Untrusted`, or "" if there is none.
func (m *Model) bareIn(k string, seen map[string]bool) string {
	if m.Marked[k] || seen[k] {
		return ""
	}
	seen[k] = true
	field := func(ns string, f Field) string {
		at := k + "." + f.Name
		if m.Marked[at] || f.Type.Base == "void" {
			return ""
		}
		if t, ok := m.lookup(ns, f.Type.Base); ok && m.hasType(t) {
			return m.bareIn(t, seen)
		}
		return at
	}
	if d := m.Typedefs[k]; d != nil {
		if t, ok := m.lookup(d.Namespace, d.Type.Base); ok && m.hasType(t) {
			return m.bareIn(t, seen)
		}
		return k
	}
	if d := m.Structs[k]; d != nil {
		for _, f := range d.Fields {
			if bare := field(d.Namespace, f); bare != "" {
				return bare
			}
		}
		return ""
	}
	if d := m.Unions[k]; d != nil {
		for _, a := range d.Arms {
			if bare := field(d.Namespace, a.Field); bare != "" {
				return bare
			}
		}
		if d.Default != nil {
			return field(d.Namespace, *d.Default)
		}
		return ""
	}
	return k // an enum or a built-in type
}

func (m *Model) typeOrigin(k string) string {
	switch {
	case m.Structs[k] != nil:
		return m.Structs[k].Origin.Path
	case m.Unions[k] != nil:
		return m.Unions[k].Origin.Path
	case m.Typedefs[k] != nil:
		return m.Typedefs[k].Origin.Path
	case m.Enums[k] != nil:
		return m.Enums[k].Origin.Path
	}
	return ""
}

func programNumbers(m *Model) map[uint32]bool {
	o := map[uint32]bool{}
	for _, p := range m.Programs {
		o[uint32(p.Number)] = true
	}
	return o
}

// CheckWireLimits applies the U rules to the head revision; the base model
// tells which exemptions this change made stale.
func CheckWireLimits(base, head *WireLimits, enforced bool, baseModel, headModel *Model) []Finding {
	l := effectiveLimits(base, head, enforced)
	hs, unresolved := surfaceOf(headModel, l)
	bs, _ := surfaceOf(baseModel, l)
	landFirst := "; it holds once that change is on the base branch"
	var out []Finding

	for _, k := range sortedKeys(hs.sites) {
		if _, ok := l.Unbounded[k]; ok {
			continue
		}
		site := hs.sites[k]
		remedy := "give it a bound, a const the largest valid message fits, so the sender cannot choose what the receiver allocates"
		if _, pending := head.Unbounded[k]; pending && enforced {
			remedy += ". This change's `unbounded` line does not exempt it: an exemption needs a change of its own" + landFirst
		} else {
			remedy += ". To keep it unbounded on purpose, add `unbounded " + k + " # <reason>` to " + wireLimitsFile + " in a change of its own" + landFirst
		}
		out = append(out, Finding{Rule: "U1", Subject: k, Detail: fmt.Sprintf("`%s` has no bound, and untrusted input reaches it: %s", site.decl, site.root), Remedy: remedy, HeadOrigin: site.origin, Gated: enforced})
	}

	headCycles := hs.cycles()
	for _, c := range headCycles {
		exempt := true
		for _, k := range c {
			if _, ok := l.Recursive[k]; !ok {
				exempt = false
			}
		}
		if exempt {
			continue
		}
		out = append(out, Finding{Rule: "U2", Subject: "recursive " + strings.Join(c, ", "), Detail: "decoders recurse into it as deep as a value nests, and untrusted input reaches it: " + hs.reach[c[0]], Remedy: "use fixed nesting, or a pre-order list with counts (thruput-protocol#319). To keep it on purpose, add `recursive <type> # <reason>` for each type in the cycle to " + wireLimitsFile + " in a change of its own" + landFirst, HeadOrigin: hs.cycleOrigins(c), Gated: enforced})
	}

	stale := func(subject, line string, wasLive bool) {
		f := Finding{Rule: "U3", Subject: subject, Remedy: "delete `" + line + "` from " + wireLimitsFile + ", so that it cannot exempt a later regression", HeadOrigin: wireLimitsFile}
		if wasLive {
			f.Detail = "this change made the exemption stale"
			f.Gated = enforced
		} else {
			f.Detail = "the exemption was already stale before this change"
		}
		out = append(out, f)
	}
	for _, k := range sortedKeys(l.Unbounded) {
		if _, live := hs.sites[k]; !live {
			_, was := bs.sites[k]
			stale("unbounded "+k, "unbounded "+k, was)
		}
	}
	for _, k := range sortedKeys(l.Recursive) {
		if !hs.inCycle(k) {
			stale("recursive "+k, "recursive "+k, bs.inCycle(k))
		}
	}
	headPrograms, basePrograms := programNumbers(headModel), programNumbers(baseModel)
	for _, n := range sortedUint32Keys(l.Trusted) {
		if !headPrograms[n] {
			line := fmt.Sprintf("trusted 0x%x", n)
			stale(line, line, basePrograms[n])
		}
	}
	headSlots, baseSlots := procedureSlots(headModel, l), procedureSlots(baseModel, l)
	for _, k := range sortedKeys(l.TrustedAt) {
		if !headSlots[k] {
			stale("trusted "+k, "trusted "+k, baseSlots[k])
		}
	}
	for _, k := range unresolved {
		f := Finding{Rule: "U3", Subject: "root " + k, Detail: "the root names no type, so it guards nothing", Remedy: "name a type as `<namespace>.<name>`, or delete the line", HeadOrigin: wireLimitsFile}
		_, inHead := head.Roots[k]
		f.Gated = enforced && inHead
		out = append(out, f)
	}

	for _, k := range sortedKeys(l.Peers) {
		slots, ok := peerSlots(headModel, k)
		if !ok {
			_, inHead := head.Peers[k]
			out = append(out, Finding{Rule: "U3", Subject: "peer " + k, Detail: "it names no program version and no type, so it guards nothing", Remedy: "name a version as `<namespace>.<program>.<version>` or a type as `<namespace>.<name>`, or delete the line", HeadOrigin: wireLimitsFile, Gated: enforced && inHead})
		}
		for _, s := range slots {
			if bare := headModel.bareIn(s.typ, map[string]bool{}); bare != "" {
				out = append(out, Finding{Rule: "U4", Subject: s.name, Detail: fmt.Sprintf("a peer sends it, and `%s` decodes without a check", bare), Remedy: "mark its type `// #[rust(untrusted)]`, and give the type a `Validate` impl in thruput-protocol-rs", HeadOrigin: s.origin, Gated: enforced})
			}
		}
	}
	return out
}

func sortedUint32Keys[V any](m map[uint32]V) []uint32 {
	o := make([]uint32, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool { return o[i] < o[j] })
	return o
}
