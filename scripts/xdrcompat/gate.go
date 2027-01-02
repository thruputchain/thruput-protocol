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
		case f[0] == "gate" && len(f) == 2 && f[1] != "program":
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

// MissingGatedPrograms returns gated program numbers that no model declares,
// for the same reason as MissingGatedFiles.
func MissingGatedPrograms(g *Gate, models ...*Model) []uint32 {
	declared := map[uint32]bool{}
	for _, m := range models {
		for _, p := range m.Programs {
			declared[uint32(p.Number)] = true
		}
	}
	var missing []uint32
	for _, num := range sortedIntKeys(g.Programs) {
		if !declared[num] {
			missing = append(missing, num)
		}
	}
	return missing
}

// loadGateAt reads rpc-gate.txt from ref with git. The working directory is
// never read. A missing file is an empty gate; any git failure is an error.
func loadGateAt(repo, ref string) (*Gate, error) {
	text, _, err := readFileAt(repo, ref, gateFile)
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
	findings = append(findings, closedEnumUseSites(base, head, gated)...)
	findings = append(findings, versionLifecycleFindings(g, base, head, gated)...)
	// ApplyGate knows only the listed programs, not those gated by their file.
	for i, f := range findings {
		if f.ProgramNumber != nil && gated[*f.ProgramNumber] {
			findings[i].Gated = true
		}
	}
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
//  4. A version that was never issued may not be retired, because the
//     retirement would reserve its number for good.
//  5. A gated program keeps at least one version across a change, even when
//     the removed versions are retired. Otherwise a peer built before the
//     change and one built after it share no version.
//  6. A gated program may not drop its newest version and keep an older one.
func versionLifecycleFindings(g *Gate, base, head *Model, gated map[uint32]bool) []Finding {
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
	for _, num := range sortedIntKeys(g.Retired) {
		name, newest, added := "", -1, false
		for _, p := range base.Programs {
			if uint32(p.Number) == num {
				name = p.Name
				for vn := range p.Versions {
					newest = max(newest, vn)
				}
			}
		}
		for _, p := range head.Programs {
			if uint32(p.Number) == num && name == "" {
				name, added = p.Name, true
			}
		}
		// A program this change adds has issued nothing. One that neither
		// model declares may come from an excluded file, and an empty base (an
		// initial push) says nothing about what was issued.
		if name == "" || added && len(base.Programs) == 0 {
			continue
		}
		for _, vn := range sortedIntKeys(g.Retired[num]) {
			if g.BaseRetired[num][vn] || int(vn) <= newest {
				continue
			}
			out = append(out, Finding{
				Rule:          "R10",
				Subject:       fmt.Sprintf("program 0x%x version %d", num, vn),
				Detail:        fmt.Sprintf("is listed as retired in %s but was never issued", gateFile),
				Remedy:        "remove the `retired` line; once merged it reserves the number for good",
				HeadOrigin:    gateFile,
				Program:       name,
				ProgramNumber: &num,
				Version:       &vn,
				Gated:         true,
			})
		}
	}
	pm := stableMatches(base.Programs, head.Programs, func(p *Program) (string, string) { return p.Name, firstOrigin(p) })
	for _, pk := range sortedKeys(base.Programs) {
		p, np := base.Programs[pk], head.Programs[pm[pk]]
		num := uint32(p.Number)
		// R7 reports a deleted program, and no retirement excuses it.
		if np == nil || !gated[num] {
			continue
		}
		was, now := sortedIntKeys(p.Versions), sortedIntKeys(np.Versions)
		if len(was) == 0 {
			continue
		}
		if slices.ContainsFunc(was, func(vn int) bool { return np.Versions[vn] != nil }) {
			// Dropping the newest version strands the older one: the dropped
			// number is reserved, and the next one would not be adjacent.
			if newest := was[len(was)-1]; now[len(now)-1] < newest {
				out = append(out, Finding{
					Rule:          "R9",
					Subject:       fmt.Sprintf("program %s (0x%x)", p.Name, num),
					Detail:        fmt.Sprintf("drops its newest version %d and keeps an older one: %v -> %v", newest, was, now),
					Remedy:        "retire the oldest version instead; no later version could be adjacent to the one left",
					BaseOrigin:    allOrigins(p),
					HeadOrigin:    allOrigins(np),
					Program:       p.Name,
					ProgramNumber: &num,
					Gated:         true,
				})
			}
			continue
		}
		out = append(out, Finding{
			Rule:          "R9",
			Subject:       fmt.Sprintf("program %s (0x%x)", p.Name, num),
			Detail:        fmt.Sprintf("has no version in common with the base: %v -> %v", was, now),
			Remedy:        "add the new version next to an old one; retire the old one in a later release, once no supported release calls it",
			BaseOrigin:    allOrigins(p),
			HeadOrigin:    allOrigins(np),
			Program:       p.Name,
			ProgramNumber: &num,
			Gated:         true,
		})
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

// enumUse is one field that carries a named enum.
type enumUse struct {
	path   string // from the procedure, such as "result.code"
	enum   string // model key
	values string
}

// enumUses returns every field of a procedure that carries a named enum. Two
// procedures with the same wire signature list their uses in the same order.
func (m *Model) enumUses(ns string, pr Proc) []enumUse {
	out := m.enumUsesIn(ns, Field{Name: "result", Type: pr.Ret}, "", nil)
	for i, arg := range pr.Args {
		out = append(out, m.enumUsesIn(ns, Field{Name: fmt.Sprintf("arg%d", i+1), Type: arg}, "", nil)...)
	}
	return out
}

// enumUsesIn follows wireType: within holds the declarations being expanded,
// so a recursive type ends but a type used twice is listed twice.
func (m *Model) enumUsesIn(ns string, f Field, parent string, within []string) []enumUse {
	path := strings.TrimPrefix(parent+"."+f.Name, ".")
	s, u := f.Type.Struct, f.Type.Union
	if s == nil && u == nil {
		k, ok := m.lookup(ns, f.Type.Base)
		if !ok || slices.Contains(within, k) {
			return nil
		}
		if e := m.Enums[k]; e != nil {
			return []enumUse{{path, k, m.enumValues(e, e.Namespace)}}
		}
		within = append(slices.Clone(within), k)
		if td := m.Typedefs[k]; td != nil {
			return m.enumUsesIn(td.Namespace, Field{Name: f.Name, Type: td.Type}, parent, within)
		}
		if s = m.Structs[k]; s != nil {
			ns = s.Namespace
		}
		if u = m.Unions[k]; u != nil {
			ns = u.Namespace
		}
	}
	var out []enumUse
	if s != nil {
		for _, member := range s.Fields {
			out = append(out, m.enumUsesIn(ns, member, path, within)...)
		}
	}
	if u != nil {
		out = append(out, m.enumUsesIn(ns, u.Discriminant, path, within)...)
		arms := slices.Clone(u.Arms)
		slices.SortFunc(arms, func(a, b Arm) int {
			return strings.Compare(m.armLabels(u, a, ns), m.armLabels(u, b, ns))
		})
		for _, arm := range arms {
			out = append(out, m.enumUsesIn(ns, arm.Field, path, within)...)
		}
		if u.Default != nil {
			out = append(out, m.enumUsesIn(ns, *u.Default, path, within)...)
		}
	}
	return out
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
				for _, use := range m.enumUses(p.Namespace, v.Procs[pn]) {
					if _, exists := enums[use.enum]; !exists {
						enums[use.enum] = p.Name
					}
				}
			}
		}
	}
	return enums
}

// closedEnumUseSites reports a procedure of a gated program that keeps its
// number and layout but carries different enum values in some field, for
// example because its result changed to another enum with more cases. Both enums
// are one integer on the wire, so the signature check does not see it. A field
// that keeps its enum is left to the findings about that enum.
func closedEnumUseSites(base, head *Model, gated map[uint32]bool) []Finding {
	pm := stableMatches(base.Programs, head.Programs, func(p *Program) (string, string) { return p.Name, firstOrigin(p) })
	em := stableMatches(base.Enums, head.Enums, func(d *Enum) (string, string) { return d.Name, d.Origin.Path })
	var out []Finding
	for _, pk := range sortedKeys(base.Programs) {
		p := base.Programs[pk]
		np := head.Programs[pm[pk]]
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
				// R1 already reports a changed layout, whose fields do not line up.
				if base.procWireSignature(pr, p.Namespace) != head.procWireSignature(npr, np.Namespace) {
					continue
				}
				was, now := base.enumUses(p.Namespace, pr), head.enumUses(np.Namespace, npr)
				var changed strings.Builder
				for i := range was {
					if em[was[i].enum] != now[i].enum && was[i].values != now[i].values {
						fmt.Fprintf(&changed, "\n         %s: %s -> %s", now[i].path, was[i].values, now[i].values)
					}
				}
				if changed.Len() == 0 {
					continue
				}
				out = append(out, Finding{
					Rule:          "R4",
					Subject:       fmt.Sprintf("%s.%s proc %d (%s)", p.Name, v.Name, pn, pr.Name),
					Detail:        "the enum values it carries changed" + changed.String(),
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
