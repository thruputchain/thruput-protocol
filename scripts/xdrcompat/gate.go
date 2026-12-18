package main

import (
	"fmt"
	"strconv"
	"strings"
)

// gateFile is read from the base and head revisions at the repository root.
const gateFile = "rpc-gate.txt"

// Gate lists the files and program numbers whose findings block CI, and the
// interface versions that were retired on purpose.
type Gate struct {
	Files    map[string]bool
	Programs map[uint32]bool
	Retired  map[uint32]map[uint32]bool
}

// ParseGate reads rpc-gate.txt. One directive per line; '#' starts a comment.
//
//	gate <file.x>
//	gate program <program-number>
//	retired <program-number> <version-number>
//
// Program numbers are hex (0x20000000) or decimal.
func ParseGate(text string) (*Gate, error) {
	g := &Gate{Files: map[string]bool{}, Programs: map[uint32]bool{}, Retired: map[uint32]map[uint32]bool{}}
	for i, line := range strings.Split(text, "\n") {
		if c := strings.Index(line, "#"); c >= 0 {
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
// rpc-gate.txt or its own `gate` line. Retired versions come from the head
// only: adding a `retired` line in the same change is how a version is removed
// on purpose.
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
	return hg, nil
}

// ApplyGate drops R7 findings for retired versions and marks findings that
// involve a gated file. A finding involves a file when the file is in its
// base or head origin (an origin may list several files).
func ApplyGate(g *Gate, findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Rule == "R7" && g.Retired[f.ProgramNumber][f.Version] {
			continue
		}
		if f.ProgramNumber != 0 && g.Programs[f.ProgramNumber] {
			f.Gated = true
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
	return ApplyGate(g, append(Check(base, head), closedEnumAdditions(g, base, head)...))
}

// reachableEnums returns the qualified names of every enum reachable from any
// program declared in a gated file or listed in g.Programs.
func reachableEnums(g *Gate, m *Model) map[string]string {
	enums := map[string]string{}
	seen := map[string]bool{}
	var visit func(ns, name, via string)
	visit = func(ns, name, via string) {
		k, ok := m.lookup(ns, name)
		if !ok || seen[k] || !m.hasType(k) {
			return
		}
		seen[k] = true
		switch {
		case m.Enums[k] != nil:
			if _, exists := enums[k]; !exists {
				enums[k] = via
			}
		case m.Typedefs[k] != nil:
			td := m.Typedefs[k]
			visit(td.Namespace, td.Type.Base, via)
		case m.Structs[k] != nil:
			s := m.Structs[k]
			for _, f := range s.Fields {
				visit(s.Namespace, f.Type.Base, via)
			}
		case m.Unions[k] != nil:
			u := m.Unions[k]
			visit(u.Namespace, u.Discriminant.Type.Base, via)
			for _, arm := range u.Arms {
				visit(u.Namespace, arm.Field.Type.Base, via)
			}
			if u.Default != nil {
				visit(u.Namespace, u.Default.Type.Base, via)
			}
		}
	}
	for _, pk := range sortedKeys(m.Programs) {
		p := m.Programs[pk]
		gated := g.Programs[uint32(p.Number)]
		for _, o := range p.Origins {
			if g.Files[o.Path] {
				gated = true
			}
		}
		if !gated {
			continue
		}
		for _, vn := range sortedIntKeys(p.Versions) {
			v := p.Versions[vn]
			for _, pn := range sortedIntKeys(v.Procs) {
				pr := v.Procs[pn]
				visit(p.Namespace, pr.Ret.Base, p.Name)
				for _, arg := range pr.Args {
					visit(p.Namespace, arg.Base, p.Name)
				}
			}
		}
	}
	return enums
}

// closedEnumAdditions reports cases added to an existing enum in a gated file
// or transitively reachable from a gated program. Enums on gated interfaces are
// closed (docs/rpc-conventions.md): an old client cannot decode a new enum
// value, so a new value needs a new program version. Elsewhere appending a case
// is normal, so this is not part of Check.
func closedEnumAdditions(g *Gate, base, head *Model) []Finding {
	baseReach := reachableEnums(g, base)
	headReach := reachableEnums(g, head)
	var out []Finding
	em := stableMatches(base.Enums, head.Enums, func(d *Enum) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(em) {
		hk := em[bk]
		a, b := base.Enums[bk], head.Enums[hk]
		direct := g.Files[a.Origin.Path] || g.Files[b.Origin.Path]
		via := headReach[hk]
		if via == "" {
			via = baseReach[bk]
		}
		if !direct && via == "" {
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
