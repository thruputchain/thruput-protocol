package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// gateFile is read from the base and head revisions at the repository root.
const gateFile = "rpc-gate.txt"

// defaultMaxLiveVersions is the maximum number of concurrent version blocks
// allowed on a gated program (N and N+1 per docs/rpc-conventions.md §3) unless
// overridden with `allow-versions`.
const defaultMaxLiveVersions = 2

// Gate lists the files and program numbers whose findings block CI, the
// interface versions that were retired on purpose, and any per-program live
// version cap overrides.
type Gate struct {
	Files         map[string]bool
	Programs      map[uint32]bool
	Retired       map[uint32]map[uint32]bool
	AllowVersions map[uint32]uint32
	// BaseRetired holds the base revision's retirements. A retired version
	// number stays reserved, so the head may neither reuse it nor drop the line.
	BaseRetired map[uint32]map[uint32]bool
}

// ParseGate reads rpc-gate.txt. One directive per line; '#' starts a comment.
//
//	gate <file.x>
//	gate program <program-number>
//	retired <program-number> <version-number> # <reason>
//	allow-versions <program-number> <max-versions> # <reason>
//
// Program numbers are hex (0x20000000) or decimal.
func ParseGate(text string) (*Gate, error) {
	g := &Gate{
		Files:         map[string]bool{},
		Programs:      map[uint32]bool{},
		Retired:       map[uint32]map[uint32]bool{},
		AllowVersions: map[uint32]uint32{},
	}
	for i, line := range strings.Split(text, "\n") {
		comment := ""
		if c := strings.Index(line, "#"); c >= 0 {
			comment = strings.TrimSpace(line[c+1:])
			line = line[:c]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch {
		case f[0] == "gate" && len(f) == 2:
			g.Files[f[1]] = true
		case f[0] == "gate" && len(f) == 3 && f[1] == "program":
			num, err := parseNumber(f[2])
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad program number %q", gateFile, i+1, f[2])
			}
			g.Programs[num] = true
		case f[0] == "retired" && len(f) == 3:
			if comment == "" {
				return nil, fmt.Errorf("%s:%d: retired requires a '# reason' comment", gateFile, i+1)
			}
			num, err := parseNumber(f[1])
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad program number %q", gateFile, i+1, f[1])
			}
			n, err := strconv.ParseUint(f[2], 10, 32)
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad version number %q", gateFile, i+1, f[2])
			}
			if g.Retired[num] == nil {
				g.Retired[num] = map[uint32]bool{}
			}
			g.Retired[num][uint32(n)] = true
		case f[0] == "allow-versions" && len(f) == 3:
			if comment == "" {
				return nil, fmt.Errorf("%s:%d: allow-versions requires a '# reason' comment", gateFile, i+1)
			}
			num, err := parseNumber(f[1])
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad program number %q", gateFile, i+1, f[1])
			}
			maxV, err := strconv.ParseUint(f[2], 10, 32)
			if err != nil || maxV == 0 {
				return nil, fmt.Errorf("%s:%d: bad version limit %q", gateFile, i+1, f[2])
			}
			g.AllowVersions[num] = uint32(maxV)
		default:
			return nil, fmt.Errorf("%s:%d: bad directive %q", gateFile, i+1, strings.TrimSpace(line))
		}
	}
	return g, nil
}

func parseNumber(s string) (uint32, error) {
	base := 10
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s, base = s[2:], 16
	}
	n, err := strconv.ParseUint(s, base, 32)
	return uint32(n), err
}

// MissingGatedFiles returns gated files that exist at neither revision, so a
// typo in rpc-gate.txt does not pass silently. Callers warn; it is not an error.
func MissingGatedFiles(repo string, g *Gate, base, head string) ([]string, error) {
	var missing []string
	for _, f := range sortedKeys(g.Files) {
		found := false
		for _, ref := range []string{base, head} {
			out, err := gitOutput(repo, "ls-tree", "--name-only", ref, "--", f)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(out) != "" {
				found = true
			}
		}
		if !found {
			missing = append(missing, f)
		}
	}
	return missing, nil
}

// loadGateAt reads rpc-gate.txt from ref with git. The working directory is
// never read. A missing file is an empty gate; any git failure is an error.
func loadGateAt(repo, ref string) (*Gate, error) {
	listing, err := gitOutput(repo, "ls-tree", "--name-only", ref, "--", gateFile)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(listing) == "" {
		return ParseGate("")
	}
	text, err := gitOutput(repo, "show", ref+":"+gateFile)
	if err != nil {
		return nil, err
	}
	return ParseGate(text)
}

// LoadGate returns the gate for a comparison. Gated files are the union of the
// base and head gates, so a change cannot ungate a file by deleting
// rpc-gate.txt or its own `gate` line. The retirements that excuse a removal
// come from the head only: adding a `retired` line in the same change is how a
// version is removed on purpose. The base's retirements are kept in
// BaseRetired.
func LoadGate(repo, base, head string) (*Gate, error) {
	bg, err := loadGateAt(repo, base)
	if err != nil {
		return nil, err
	}
	hg, err := loadGateAt(repo, head)
	if err != nil {
		return nil, err
	}
	for f := range bg.Files {
		hg.Files[f] = true
	}
	for num := range bg.Programs {
		hg.Programs[num] = true
	}
	hg.BaseRetired = bg.Retired
	return hg, nil
}

// ApplyGate drops R7 findings for retired versions and marks findings that
// involve a gated file. A finding involves a file when the file is in its
// base or head origin (an origin may list several files).
func ApplyGate(g *Gate, findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Rule == "R7" && f.ProgramNumber != nil && f.Version != nil && g.Retired[*f.ProgramNumber][*f.Version] {
			continue
		}
		for _, num := range []*uint32{f.ProgramNumber, f.NewProgramNumber} {
			if num != nil && g.Programs[*num] {
				f.Gated = true
			}
		}
		for _, origin := range []string{f.BaseOrigin, f.HeadOrigin} {
			for _, path := range strings.Split(origin, ", ") {
				if g.Files[path] {
					f.Gated = true
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// GatedCheck runs Check plus the rules that hold only for gated files, then
// applies the gate.
func GatedCheck(g *Gate, base, head *Model) []Finding {
	gated := gatedProgramNumbers(g, base, head)
	baseReach, headReach := reachableEnums(base, gated), reachableEnums(head, gated)
	findings := Check(base, head)
	for i, f := range findings {
		if f.Rule != "R4" {
			continue
		}
		via, reachable := headReach[f.headEnum]
		if !reachable {
			via, reachable = baseReach[f.baseEnum]
		}
		if reachable {
			findings[i].Gated = true
			findings[i].Detail += fmt.Sprintf(" (reachable from gated program %s)", via)
		}
	}
	findings = append(findings, closedEnumAdditions(g, base, head, baseReach, headReach)...)
	// A changed enum already explains a changed use site, so report use sites
	// only when nothing else does.
	if !slices.ContainsFunc(findings, func(f Finding) bool { return f.Rule == "R4" && f.Gated }) {
		findings = append(findings, closedEnumUseSites(base, head, gated)...)
	}
	findings = append(findings, versionLifecycleFindings(g, head, gated)...)
	return ApplyGate(g, findings)
}

// gatedProgramNumbers returns the numbers of the programs that are listed in
// g.Programs or declared in a gated file in any of the models. Reading the
// base as well as the head keeps a program gated when a change moves it out of
// a gated file.
func gatedProgramNumbers(g *Gate, models ...*Model) map[uint32]bool {
	gated := map[uint32]bool{}
	for num := range g.Programs {
		gated[num] = true
	}
	for _, m := range models {
		for _, p := range m.Programs {
			for _, o := range p.Origins {
				if g.Files[o.Path] {
					gated[uint32(p.Number)] = true
				}
			}
		}
	}
	return gated
}

// versionLifecycleFindings enforces the maintenance-window guards on head:
//  1. A version marked `retired` in rpc-gate.txt stays reserved: it may not
//     be declared again, and its `retired` line may not be deleted.
//  2. A gated program may carry at most defaultMaxLiveVersions (N and N+1)
//     concurrent version blocks unless overridden via `allow-versions`.
//  3. The live versions of a gated program are adjacent.
func versionLifecycleFindings(g *Gate, head *Model, gated map[uint32]bool) []Finding {
	var out []Finding
	for _, num := range sortedIntKeys(g.BaseRetired) {
		for _, vn := range sortedIntKeys(g.BaseRetired[num]) {
			if g.Retired[num][vn] {
				continue
			}
			out = append(out, Finding{
				Rule:          "R10",
				Subject:       fmt.Sprintf("program 0x%x version %d", num, vn),
				Detail:        fmt.Sprintf("its `retired` line was removed from %s", gateFile),
				Remedy:        "keep the line; a retired version number stays reserved",
				HeadOrigin:    gateFile,
				ProgramNumber: &num,
				Version:       &vn,
				Gated:         true,
			})
		}
	}
	for _, pk := range sortedKeys(head.Programs) {
		p := head.Programs[pk]
		num := uint32(p.Number)
		versions := sortedIntKeys(p.Versions)
		for _, vn := range versions {
			if g.Retired[num][uint32(vn)] || g.BaseRetired[num][uint32(vn)] {
				v := p.Versions[vn]
				out = append(out, Finding{
					Rule:          "R10",
					Subject:       fmt.Sprintf("%s version %s (=%d)", p.Name, v.Name, vn),
					Detail:        fmt.Sprintf("version %d of 0x%x is listed as retired in %s and cannot be reused", vn, num, gateFile),
					Remedy:        "allocate a new version number instead of reusing a retired one",
					HeadOrigin:    v.Origin.Path,
					Program:       p.Name,
					ProgramNumber: &num,
					Version:       number(vn),
					Gated:         true,
				})
			}
		}
		if !gated[num] {
			continue
		}
		limit := uint32(defaultMaxLiveVersions)
		if override, ok := g.AllowVersions[num]; ok {
			limit = override
		}
		if uint32(len(versions)) > limit {
			out = append(out, Finding{
				Rule:          "R9",
				Subject:       fmt.Sprintf("program %s (0x%x)", p.Name, num),
				Detail:        fmt.Sprintf("has %d live versions; maximum allowed is %d (N and N+1)", len(versions), limit),
				Remedy:        fmt.Sprintf("retire the oldest version via `retired 0x%x <ver> # <reason>`, or add `allow-versions 0x%x %d # <reason>` to %s", num, num, len(versions), gateFile),
				HeadOrigin:    allOrigins(p),
				Program:       p.Name,
				ProgramNumber: &num,
				Gated:         true,
			})
		}
		for i := 1; i < len(versions); i++ {
			if versions[i] != versions[i-1]+1 {
				out = append(out, Finding{
					Rule:          "R9",
					Subject:       fmt.Sprintf("program %s (0x%x)", p.Name, num),
					Detail:        fmt.Sprintf("live versions %v are not adjacent", versions),
					Remedy:        "a server offers one range low..high; keep every version in between until it is retired",
					HeadOrigin:    allOrigins(p),
					Program:       p.Name,
					ProgramNumber: &num,
					Gated:         true,
				})
				break
			}
		}
	}
	return out
}

// enumsReachedFrom returns the keys of the enums that types reach, in the
// order they are first met.
func (m *Model) enumsReachedFrom(ns string, types []TypeSpec) []string {
	var out []string
	seen := map[string]bool{}
	var visit func(ns string, t TypeSpec)
	visit = func(ns string, t TypeSpec) {
		// An anonymous struct or union has no model entry, only its members.
		for _, member := range t.Inline {
			visit(ns, member)
		}
		k, ok := m.lookup(ns, t.Base)
		if !ok || seen[k] || !m.hasType(k) {
			return
		}
		seen[k] = true
		switch {
		case m.Enums[k] != nil:
			out = append(out, k)
		case m.Typedefs[k] != nil:
			td := m.Typedefs[k]
			visit(td.Namespace, td.Type)
		case m.Structs[k] != nil:
			s := m.Structs[k]
			for _, f := range s.Fields {
				visit(s.Namespace, f.Type)
			}
		case m.Unions[k] != nil:
			u := m.Unions[k]
			visit(u.Namespace, u.Discriminant.Type)
			for _, arm := range u.Arms {
				visit(u.Namespace, arm.Field.Type)
			}
			if u.Default != nil {
				visit(u.Namespace, u.Default.Type)
			}
		}
	}
	for _, t := range types {
		visit(ns, t)
	}
	return out
}

func procTypes(pr Proc) []TypeSpec {
	return append([]TypeSpec{pr.Ret}, pr.Args...)
}

// reachableEnums maps every enum that a gated program reaches to the name of
// the first such program.
func reachableEnums(m *Model, gated map[uint32]bool) map[string]string {
	enums := map[string]string{}
	for _, pk := range sortedKeys(m.Programs) {
		p := m.Programs[pk]
		if !gated[uint32(p.Number)] {
			continue
		}
		for _, vn := range sortedIntKeys(p.Versions) {
			v := p.Versions[vn]
			for _, pn := range sortedIntKeys(v.Procs) {
				for _, k := range m.enumsReachedFrom(p.Namespace, procTypes(v.Procs[pn])) {
					if _, exists := enums[k]; !exists {
						enums[k] = p.Name
					}
				}
			}
		}
	}
	return enums
}

// closedValues renders the value set of each enum a procedure reaches.
func (m *Model) closedValues(ns string, pr Proc) []string {
	var out []string
	for _, k := range m.enumsReachedFrom(ns, procTypes(pr)) {
		e := m.Enums[k]
		values := make([]string, 0, len(e.Cases))
		for _, raw := range e.Cases {
			values = append(values, m.constValue(e.Namespace, raw))
		}
		slices.Sort(values)
		out = append(out, "{"+strings.Join(values, ",")+"}")
	}
	return out
}

// closedEnumUseSites reports a procedure of a gated program that keeps its
// number but reaches different enum values, for example because its result
// changed to another enum with more cases. Both enums are one integer on the
// wire, so the signature check does not see it.
func closedEnumUseSites(base, head *Model, gated map[uint32]bool) []Finding {
	headByNumber := map[int]*Program{}
	for _, pk := range sortedKeys(head.Programs) {
		p := head.Programs[pk]
		if _, exists := headByNumber[p.Number]; !exists {
			headByNumber[p.Number] = p
		}
	}
	var out []Finding
	for _, pk := range sortedKeys(base.Programs) {
		p := base.Programs[pk]
		np := headByNumber[p.Number]
		if np == nil || !gated[uint32(p.Number)] {
			continue
		}
		for _, vn := range sortedIntKeys(p.Versions) {
			v, nv := p.Versions[vn], np.Versions[vn]
			if nv == nil {
				continue
			}
			for _, pn := range sortedIntKeys(v.Procs) {
				pr := v.Procs[pn]
				npr, kept := nv.Procs[pn]
				if !kept {
					continue
				}
				was, now := base.closedValues(p.Namespace, pr), head.closedValues(np.Namespace, npr)
				if slices.Equal(was, now) {
					continue
				}
				out = append(out, Finding{
					Rule:          "R4",
					Subject:       fmt.Sprintf("%s.%s proc %d (%s)", p.Name, v.Name, pn, pr.Name),
					Detail:        fmt.Sprintf("the enum values it carries changed\n         was: %s\n         now: %s", strings.Join(was, " "), strings.Join(now, " ")),
					Remedy:        "enums on gated interfaces are closed; add the value in a new program version",
					BaseOrigin:    pr.Origin.Path,
					HeadOrigin:    npr.Origin.Path,
					Program:       p.Name,
					ProgramNumber: number(p.Number),
					Version:       number(vn),
					Gated:         true,
				})
			}
		}
	}
	return out
}

// closedEnumAdditions reports cases added to an existing enum in a gated file
// or transitively reachable from a gated program. Enums on gated interfaces are
// closed (docs/rpc-conventions.md): an old client cannot decode a new enum
// value, so a new value needs a new program version. Elsewhere appending a case
// is normal, so this is not part of Check.
func closedEnumAdditions(g *Gate, base, head *Model, baseReach, headReach map[string]string) []Finding {
	var out []Finding
	em := stableMatches(base.Enums, head.Enums, func(d *Enum) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(em) {
		hk := em[bk]
		a, b := base.Enums[bk], head.Enums[hk]
		direct := g.Files[a.Origin.Path] || g.Files[b.Origin.Path]
		via, reachable := headReach[hk]
		if !reachable {
			via, reachable = baseReach[bk]
		}
		if !direct && !reachable {
			continue
		}
		for _, c := range sortedKeys(b.Cases) {
			if _, present := a.Cases[c]; !present {
				detail := fmt.Sprintf("case %s = %s was added to a closed enum", c, head.constValue(b.Namespace, b.Cases[c]))
				if !direct {
					detail += fmt.Sprintf(" (reachable from gated program %s)", via)
				}
				out = append(out, Finding{Rule: "R4", Subject: "enum " + b.Name, Detail: detail, Remedy: "enums on gated interfaces are closed; add the value in a new program version", BaseOrigin: a.Origin.Path, HeadOrigin: b.Origin.Path, Gated: true})
			}
		}
	}
	return out
}
