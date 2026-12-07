package main

import (
	"fmt"
	"sort"
	"strings"
)

type Finding struct {
	procedures []wireKey
	Rule       string `json:"rule"`
	Subject    string `json:"subject"`
	Detail     string `json:"detail"`
	Remedy     string `json:"remedy"`
	BaseOrigin string `json:"base_origin,omitempty"`
	HeadOrigin string `json:"head_origin,omitempty"`
	// Program, ProgramNumber and Version identify a removed interface version
	// (R7 only). Retirement is keyed by ProgramNumber, because two programs may
	// share a short name.
	Program       string `json:"program,omitempty"`
	ProgramNumber uint32 `json:"program_number,omitempty"`
	Version       uint32 `json:"version,omitempty"`
	// Gated is set by ApplyGate for findings that involve a gated file.
	Gated bool `json:"gated,omitempty"`
}

func (f Finding) Render() string {
	prefix := ""
	if f.Gated {
		prefix = "[gated] "
	}
	where := ""
	if f.BaseOrigin != "" || f.HeadOrigin != "" {
		where = fmt.Sprintf("\n      source: %s -> %s", dash(f.BaseOrigin), dash(f.HeadOrigin))
	}
	return fmt.Sprintf("  %s%s  %s\n      %s%s\n      -> %s", prefix, f.Rule, f.Subject, f.Detail, where, f.Remedy)
}
func dash(s string) string {
	if s == "" {
		return "(absent)"
	}
	return s
}
func sortedKeys[V any](m map[string]V) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func sortedIntKeys[K int | uint32, V any](m map[K]V) []K {
	o := make([]K, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool { return o[i] < o[j] })
	return o
}
func programsByNumber(m *Model) map[uint32]map[string]bool {
	o := map[uint32]map[string]bool{}
	for _, p := range m.Programs {
		if o[p.Number] == nil {
			o[p.Number] = map[string]bool{}
		}
		o[p.Number][p.QualifiedName()] = true
	}
	return o
}
func difference(a, b map[string]bool) []string {
	var o []string
	for k := range a {
		if !b[k] {
			o = append(o, k)
		}
	}
	sort.Strings(o)
	return o
}
func firstOrigin(p *Program) string {
	if len(p.Origins) == 0 {
		return ""
	}
	return p.Origins[0].Path
}

// allOrigins lists every file that declares the program, sorted and
// ", "-joined. A program can span files (one version each), and a finding about
// the whole program involves all of them.
func allOrigins(ps ...*Program) string {
	seen := map[string]bool{}
	var paths []string
	for _, p := range ps {
		for _, o := range p.Origins {
			if !seen[o.Path] {
				seen[o.Path] = true
				paths = append(paths, o.Path)
			}
		}
	}
	sort.Strings(paths)
	return strings.Join(paths, ", ")
}
func programOrigins(m *Model, names []string) string {
	var ps []*Program
	for _, name := range names {
		if p := m.Programs[name]; p != nil {
			ps = append(ps, p)
		}
	}
	return allOrigins(ps...)
}

// stableMatches uses qualified identity first, then source-file plus short name.
// The fallback prevents a namespace-only rename from becoming a wire finding,
// while declarations with the same short name in different files remain distinct.
func stableMatches[T any](base, head map[string]T, meta func(T) (string, string)) map[string]string {
	out := map[string]string{}
	used := map[string]bool{}
	for k := range base {
		if _, ok := head[k]; ok {
			out[k] = k
			used[k] = true
		}
	}
	for bk, bv := range base {
		if _, ok := out[bk]; ok {
			continue
		}
		bn, bo := meta(bv)
		for hk, hv := range head {
			if used[hk] {
				continue
			}
			hn, ho := meta(hv)
			if bn == hn && bo == ho {
				out[bk] = hk
				used[hk] = true
				break
			}
		}
	}
	// A declaration can move files at the same time as its namespace changes.
	// Match by short name only when that name is unique among the remaining
	// declarations on both sides; otherwise treating it as identity would
	// recreate the last-wins ambiguity this checker is meant to reject.
	baseNames, headNames := map[string][]string{}, map[string][]string{}
	for bk, bv := range base {
		if _, ok := out[bk]; !ok {
			name, _ := meta(bv)
			baseNames[name] = append(baseNames[name], bk)
		}
	}
	for hk, hv := range head {
		if !used[hk] {
			name, _ := meta(hv)
			headNames[name] = append(headNames[name], hk)
		}
	}
	for name, baseKeys := range baseNames {
		if len(baseKeys) == 1 && len(headNames[name]) == 1 {
			out[baseKeys[0]] = headNames[name][0]
		}
	}
	return out
}

func versionKeys(program uint32, v *Version) []wireKey {
	var keys []wireKey
	for _, pn := range sortedIntKeys(v.Procs) {
		keys = append(keys, wireKey{program, v.Number, pn})
	}
	return keys
}

func programKeys(p *Program) []wireKey {
	var keys []wireKey
	for _, vn := range sortedIntKeys(p.Versions) {
		keys = append(keys, versionKeys(p.Number, p.Versions[vn])...)
	}
	return keys
}

// enumProcedures indexes named enums reached through procedure signatures.
// Use a local model view so unresolved compatibility types leave no digest diagnostics.
func enumProcedures(m Model) map[string][]wireKey {
	m.problems = nil
	index := make(map[string][]wireKey)
	for _, p := range m.Programs {
		for _, v := range p.Versions {
			for n, proc := range v.Procs {
				seen := make(map[declRef]bool)
				sc := scope{p.Namespace, proc.Origin.Path}
				m.visitType(proc.Ret, sc, seen)
				for _, arg := range proc.Args {
					m.visitType(arg, sc, seen)
				}
				for r := range seen {
					if r.kind == kindEnum {
						index[r.key] = append(index[r.key], wireKey{p.Number, v.Number, n})
					}
				}
			}
		}
	}
	return index
}

func (m *Model) visitType(t TypeSpec, sc scope, seen map[declRef]bool) {
	body := t.Inline
	if body == nil {
		if isPrimitive(t.Base) {
			return
		}
		r, ok := m.resolveType(sc, t.Base)
		if !ok || seen[r] {
			return
		}
		seen[r] = true
		sc = m.declScope(r)
		switch r.kind {
		case kindTypedef:
			m.visitType(m.Typedefs[r.key].Type, sc, seen)
			return
		case kindStruct:
			body = m.Structs[r.key]
		case kindUnion:
			body = m.Unions[r.key]
		}
	}
	switch d := body.(type) {
	case *Struct:
		for _, f := range d.Fields {
			m.visitType(f.Type, sc, seen)
		}
	case *Union:
		m.visitType(d.Discriminant.Type, sc, seen)
		for _, arm := range d.Arms {
			m.visitType(arm.Field.Type, sc, seen)
		}
		if d.Default != nil {
			m.visitType(d.Default.Type, sc, seen)
		}
	}
}

func Check(base, head *Model) []Finding {
	return check(base, head, nil)
}

func check(base, head *Model, g *Gate) []Finding {
	var out []Finding
	bbn, hbn := programsByNumber(base), programsByNumber(head)
	for _, num := range sortedIntKeys(hbn) {
		added := difference(hbn[num], bbn[num])
		if len(hbn[num]) > 1 && len(added) > 0 {
			var keys []wireKey
			for _, name := range sortedKeys(hbn[num]) {
				keys = append(keys, programKeys(head.Programs[name])...)
			}
			out = append(out, Finding{procedures: keys, Rule: "R8", Subject: fmt.Sprintf("program number 0x%x", num), Detail: "new owner(s) " + strings.Join(added, ", ") + " make the owner set: " + strings.Join(sortedKeys(hbn[num]), ", "), Remedy: "program numbers identify a service on the wire; allocate a distinct number (two versions of one program may share it)", HeadOrigin: programOrigins(head, sortedKeys(hbn[num]))})
		}
	}

	pm := stableMatches(base.Programs, head.Programs, func(p *Program) (string, string) { return p.Name, firstOrigin(p) })
	for _, bk := range sortedKeys(base.Programs) {
		p := base.Programs[bk]
		hk, ok := pm[bk]
		if !ok {
			out = append(out, Finding{procedures: programKeys(p), Rule: "R7", Subject: fmt.Sprintf("program %s (0x%x)", p.Name, p.Number), Detail: "program was deleted outright", Remedy: "deprecate across a release before removing; peers still call it", BaseOrigin: allOrigins(p)})
			continue
		}
		np := head.Programs[hk]
		if np.Number != p.Number {
			out = append(out, Finding{procedures: append(programKeys(p), programKeys(np)...), Rule: "R8", Subject: "program " + p.Name, Detail: fmt.Sprintf("renumbered 0x%x -> 0x%x", p.Number, np.Number), Remedy: "program numbers are permanent; peers dial the old number", BaseOrigin: allOrigins(p), HeadOrigin: allOrigins(np)})
		}
		for _, vn := range sortedIntKeys(p.Versions) {
			v := p.Versions[vn]
			nv, ok := np.Versions[vn]
			if !ok {
				out = append(out, Finding{procedures: versionKeys(p.Number, v), Rule: "R7", Subject: fmt.Sprintf("%s version %s (=%d)", p.Name, v.Name, vn), Detail: "interface version was removed", Remedy: "serve version N alongside N+1 until peers have migrated", BaseOrigin: v.Origin.Path, Program: p.Name, ProgramNumber: uint32(p.Number), Version: uint32(vn)})
				continue
			}
			for _, pn := range sortedIntKeys(v.Procs) {
				pr := v.Procs[pn]
				npr, ok := nv.Procs[pn]
				if !ok {
					out = append(out, Finding{procedures: []wireKey{{p.Number, vn, pn}}, Rule: "R2", Subject: fmt.Sprintf("%s.%s proc %d (%s)", p.Name, v.Name, pn, pr.Name), Detail: "procedure number was removed", Remedy: "leave retired numbers reserved; never reuse them", BaseOrigin: pr.Origin.Path})
					continue
				}
				switch {
				case npr.Name != pr.Name:
					out = append(out, Finding{procedures: []wireKey{{p.Number, vn, pn}, {np.Number, vn, pn}}, Rule: "R2", Subject: fmt.Sprintf("%s.%s proc %d", p.Name, v.Name, pn), Detail: fmt.Sprintf("number reused: %s -> %s", pr.Name, npr.Name), Remedy: "allocate a new procedure number instead", BaseOrigin: pr.Origin.Path, HeadOrigin: npr.Origin.Path})
				case base.procWireSignature(pr, p.Namespace) != head.procWireSignature(npr, np.Namespace):
					oldSignature, newSignature := pr.Signature(), npr.Signature()
					if oldSignature == newSignature {
						oldSignature = base.resolvedProcSignature(pr, p.Namespace)
						newSignature = head.resolvedProcSignature(npr, np.Namespace)
					}
					out = append(out, Finding{procedures: []wireKey{{p.Number, vn, pn}, {np.Number, vn, pn}}, Rule: "R1", Subject: fmt.Sprintf("%s.%s proc %d (%s)", p.Name, v.Name, pn, pr.Name), Detail: fmt.Sprintf("signature changed\n         was: %s\n         now: %s", oldSignature, newSignature), Remedy: fmt.Sprintf("same number with a new layout is a SILENT break. Add a new procedure number, or declare %s version %d (R6).", p.Name, vn+1), BaseOrigin: pr.Origin.Path, HeadOrigin: npr.Origin.Path})
				}
			}
		}
	}

	sm := stableMatches(base.Structs, head.Structs, func(d *Struct) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(sm) {
		a, b := base.Structs[bk], head.Structs[sm[bk]]
		if base.wireDecl(bk, map[string]bool{}) != head.wireDecl(sm[bk], map[string]bool{}) {
			old, new := fieldStrings(a.Fields), fieldStrings(b.Fields)
			out = append(out, Finding{Rule: "R3", Subject: "struct " + a.Name, Detail: fieldDelta(old, new), Remedy: "XDR is positional; a decoder cannot skip or reorder. Define a new struct and reach it from a new procedure.", BaseOrigin: a.Origin.Path, HeadOrigin: b.Origin.Path})
		}
	}

	tm := stableMatches(base.Typedefs, head.Typedefs, func(d *Typedef) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(tm) {
		a, b := base.Typedefs[bk], head.Typedefs[tm[bk]]
		if base.wireDecl(bk, map[string]bool{}) != head.wireDecl(tm[bk], map[string]bool{}) {
			out = append(out, Finding{Rule: "R3", Subject: "typedef " + a.Name, Detail: fmt.Sprintf("wire layout changed\n         was: %s\n         now: %s", base.wireDecl(bk, map[string]bool{}), head.wireDecl(tm[bk], map[string]bool{})), Remedy: "typedef layouts are part of every declaration that uses them; introduce a new type and procedure/version", BaseOrigin: a.Origin.Path, HeadOrigin: b.Origin.Path})
		}
	}

	baseProcs, headProcs := enumProcedures(*base), enumProcedures(*head)
	em := stableMatches(base.Enums, head.Enums, func(d *Enum) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(em) {
		a, b := base.Enums[bk], head.Enums[em[bk]]
		keys := append(baseProcs[bk], headProcs[em[bk]]...)
		f := Finding{procedures: keys, Rule: "R4", Subject: "enum " + a.Name,
			BaseOrigin: a.Origin.Path, HeadOrigin: b.Origin.Path}
		for _, c := range sortedKeys(a.Cases) {
			ov := base.constValue(a.Namespace, a.Cases[c])
			raw, present := b.Cases[c]
			nv := head.constValue(b.Namespace, raw)
			if !present {
				f.Detail = fmt.Sprintf("case %s = %s was removed", c, ov)
				f.Remedy = "enum cases are append-only; retired names stay declared"
				out = append(out, f)
			} else if nv != ov {
				f.Detail = fmt.Sprintf("case %s renumbered %s -> %s", c, ov, nv)
				f.Remedy = "never renumber an existing case; append a new one"
				out = append(out, f)
			}
		}
		if g != nil && g.matches(f) {
			for _, c := range sortedKeys(b.Cases) {
				if _, present := a.Cases[c]; !present {
					f.Detail = fmt.Sprintf("case %s = %s was added to a closed enum", c, head.constValue(b.Namespace, b.Cases[c]))
					f.Remedy = "add the value in a new program version"
					out = append(out, f)
				}
			}
		}
	}

	um := stableMatches(base.Unions, head.Unions, func(d *Union) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(um) {
		a, b := base.Unions[bk], head.Unions[um[bk]]
		if base.wireDecl(bk, map[string]bool{}) != head.wireDecl(um[bk], map[string]bool{}) {
			out = append(out, Finding{Rule: "R3", Subject: "union " + a.Name, Detail: fmt.Sprintf("wire layout changed\n         was: %s\n         now: %s", base.wireDecl(bk, map[string]bool{}), head.wireDecl(um[bk], map[string]bool{})), Remedy: "union discriminants, case values, arm payloads, and default payloads are wire layout; define a new union and procedure/version", BaseOrigin: a.Origin.Path, HeadOrigin: b.Origin.Path})
		}
	}

	return out
}
func fieldStrings(fs []Field) []string {
	o := make([]string, len(fs))
	for i, f := range fs {
		o[i] = f.String()
	}
	return o
}
func fieldDelta(old, new []string) string {
	if equalStrings(old, new) {
		return "resolved field layout changed through a referenced typedef or constant"
	}
	inN := map[string]bool{}
	for _, f := range new {
		inN[f] = true
	}
	inO := map[string]bool{}
	for _, f := range old {
		inO[f] = true
	}
	var rm, add []string
	for _, f := range old {
		if !inN[f] {
			rm = append(rm, f)
		}
	}
	for _, f := range new {
		if !inO[f] {
			add = append(add, f)
		}
	}
	if len(rm) == 0 && len(add) == 0 {
		return fmt.Sprintf("fields reordered\n         was: %s\n         now: %s", strings.Join(old, ", "), strings.Join(new, ", "))
	}
	var p []string
	if len(rm) > 0 {
		p = append(p, "removed "+quoteAll(rm))
	}
	if len(add) > 0 {
		p = append(p, "added "+quoteAll(add))
	}
	return strings.Join(p, "; ")
}
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func quoteAll(x []string) string {
	o := make([]string, len(x))
	for i, s := range x {
		o[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(o, ", ")
}
