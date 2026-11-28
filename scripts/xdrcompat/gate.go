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
	Files   map[string]bool
	Retired map[string]map[uint32]bool
}

// ParseGate reads rpc-gate.txt. One directive per line; '#' starts a comment.
//
//	gate <file.x>
//	retired <Program> <version-number>
func ParseGate(text string) (*Gate, error) {
	g := &Gate{Files: map[string]bool{}, Retired: map[string]map[uint32]bool{}}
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
		case f[0] == "retired" && len(f) == 3:
			n, err := strconv.ParseUint(f[2], 10, 32)
			if err != nil {
				return nil, fmt.Errorf("%s:%d: bad version number %q", gateFile, i+1, f[2])
			}
			if g.Retired[f[1]] == nil {
				g.Retired[f[1]] = map[uint32]bool{}
			}
			g.Retired[f[1]][uint32(n)] = true
		default:
			return nil, fmt.Errorf("%s:%d: bad directive %q", gateFile, i+1, strings.TrimSpace(line))
		}
	}
	return g, nil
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
	return hg, nil
}

// ApplyGate drops R7 findings for retired versions and marks findings that
// involve a gated file. A finding involves a file when the file is in its
// base or head origin (an origin may list several files).
func ApplyGate(g *Gate, findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Rule == "R7" && f.Program != "" && g.Retired[f.Program][f.Version] {
			continue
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
