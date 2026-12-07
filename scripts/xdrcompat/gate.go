package main

import (
	"fmt"
	"strconv"
	"strings"
)

// gateFile is read from the base and head revisions at the repository root.
const gateFile = "rpc-gate.txt"

// Gate lists the files whose findings block CI, and the interface versions
// that were retired on purpose.
type Gate struct {
	Files      map[string]bool
	Procedures map[wireKey]bool
	Retired    map[uint32]map[uint32]bool
}

// ParseGate reads rpc-gate.txt. One directive per line; '#' starts a comment.
//
//	gate <file.x>
//	gate-proc <program-number> <version-number> <procedure-number>
//	retired <program-number> <version-number>
//
// The program number is hex (0x20000000) or decimal. Retirement is keyed by
// number because two programs can share a short name.
func ParseGate(text string) (*Gate, error) {
	g := &Gate{Files: map[string]bool{}, Procedures: map[wireKey]bool{}, Retired: map[uint32]map[uint32]bool{}}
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
		case f[0] == "retired" && len(f) == 3, f[0] == "gate-proc" && len(f) == 4:
			num, err := parseNumber(f[1])
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad program number %q", gateFile, i+1, f[1])
			}
			n, err := strconv.ParseUint(f[2], 10, 32)
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad version number %q", gateFile, i+1, f[2])
			}
			if f[0] == "gate-proc" {
				proc, err := strconv.ParseUint(f[3], 10, 32)
				if err != nil {
					return nil, fmt.Errorf("%s:%d: bad procedure number %q", gateFile, i+1, f[3])
				}
				g.Procedures[wireKey{num, uint32(n), uint32(proc)}] = true
				continue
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
	for k := range bg.Procedures {
		hg.Procedures[k] = true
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
		for _, k := range f.procedures {
			if g.Procedures[k] {
				f.Gated = true
				break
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
	return ApplyGate(g, append(Check(base, head), closedEnumAdditions(g, base, head)...))
}

// closedEnumAdditions reports cases added to an existing enum in a gated file.
// Enums in gated files are closed (docs/rpc-conventions.md): an old client
// cannot decode a new value, so a new value needs a new program version.
// Elsewhere appending a case is normal, so this is not part of Check.
func closedEnumAdditions(g *Gate, base, head *Model) []Finding {
	var out []Finding
	em := stableMatches(base.Enums, head.Enums, func(d *Enum) (string, string) { return d.Name, d.Origin.Path })
	for _, bk := range sortedKeys(em) {
		a, b := base.Enums[bk], head.Enums[em[bk]]
		if !g.Files[a.Origin.Path] && !g.Files[b.Origin.Path] {
			continue
		}
		for _, c := range sortedKeys(b.Cases) {
			if _, present := a.Cases[c]; !present {
				out = append(out, Finding{Rule: "R4", Subject: "enum " + b.Name, Detail: fmt.Sprintf("case %s = %s was added to a closed enum", c, head.constValue(b.Namespace, b.Cases[c])), Remedy: "enums in a gated file are closed; add the value in a new program version", BaseOrigin: a.Origin.Path, HeadOrigin: b.Origin.Path})
			}
		}
	}
	return out
}
