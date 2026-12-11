package analysis

import (
	"sort"
	"strings"

	"github.com/RehmanaliMomin/busfactor/internal/codeowners"
	"github.com/RehmanaliMomin/busfactor/internal/identity"
)

// Owner finding kinds.
const (
	OwnerOK          = "ok"
	OwnerDeparted    = "departed"     // listed owner has not committed in a long time
	OwnerGhost       = "ghost"        // listed owner never committed (or handle unmatched)
	OwnerTeam        = "team"         // @org/team: can't be verified from git alone
	OwnerRubberStamp = "rubber-stamp" // active, but authors none of the files they own
)

// OwnerFinding describes one CODEOWNERS entry.
type OwnerFinding struct {
	Owner    string   `json:"owner"`
	Kind     string   `json:"kind"`
	Person   int      `json:"-"`
	Name     string   `json:"matched_name,omitempty"`
	Files    int      `json:"files_owned"`
	Authored int      `json:"files_authored"`
	Patterns []string `json:"patterns"`
}

// ShadowOwner is someone who holds most of the knowledge of a directory but
// is not listed in CODEOWNERS for it.
type ShadowOwner struct {
	Dir    string  `json:"dir"`
	Person int     `json:"-"`
	Name   string  `json:"name"`
	Share  float64 `json:"share"`
}

// OwnersAudit compares CODEOWNERS with actual knowledge.
type OwnersAudit struct {
	Path      string         `json:"path"`
	Rules     int            `json:"rules"`
	Covered   int            `json:"files_covered"`
	Uncovered int            `json:"files_uncovered"`
	Findings  []OwnerFinding `json:"owners"`
	Shadows   []ShadowOwner  `json:"shadow_owners"`
}

// MatchOwner maps a CODEOWNERS owner (@login, @org/team, email) to a person.
// It returns -1 when no person matches and team=true for team handles.
func (r *Result) MatchOwner(owner string) (person int, team bool) {
	owner = strings.TrimSpace(owner)
	if strings.HasPrefix(owner, "@") && strings.Contains(owner, "/") {
		return -1, true
	}
	best := -1
	better := func(id int) {
		if best < 0 || r.People[id].Commits > r.People[best].Commits {
			best = id
		}
	}
	if !strings.HasPrefix(owner, "@") && strings.Contains(owner, "@") {
		e := strings.ToLower(owner)
		for _, p := range r.People {
			for _, pe := range p.Emails {
				if pe == e {
					better(p.ID)
				}
			}
		}
		return best, false
	}
	login := strings.ToLower(strings.TrimPrefix(owner, "@"))
	if login == "" {
		return -1, false
	}
	for _, p := range r.People {
		for _, l := range p.Logins {
			if l == login {
				better(p.ID)
			}
		}
	}
	if best >= 0 {
		return best, false
	}
	for _, p := range r.People {
		if squash(p.Name) == squash(login) {
			better(p.ID)
			continue
		}
		for _, e := range p.Emails {
			if i := strings.IndexByte(e, '@'); i > 0 && e[:i] == login {
				better(p.ID)
			}
		}
	}
	return best, false
}

func squash(s string) string {
	var b strings.Builder
	for _, r := range identity.Fold(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// AuditOwners checks a CODEOWNERS file against the analysis.
func (r *Result) AuditOwners(co *codeowners.File, dirs []Group) *OwnersAudit {
	a := &OwnersAudit{Path: co.Path, Rules: len(co.Rules)}
	type match struct {
		pid  int
		team bool
	}
	cache := map[string]match{}
	lookup := func(o string) (int, bool) {
		m, ok := cache[o]
		if !ok {
			m.pid, m.team = r.MatchOwner(o)
			cache[o] = m
		}
		return m.pid, m.team
	}
	type agg struct {
		files, authored int
		patterns        map[string]bool
	}
	per := map[string]*agg{}
	var order []string
	ownersOf := make(map[string][]string, len(r.Files))
	for _, f := range r.Files {
		owners, idx := co.Owners(f.Path)
		if idx < 0 || len(owners) == 0 {
			a.Uncovered++
			continue
		}
		a.Covered++
		ownersOf[f.Path] = owners
		for _, o := range owners {
			g, ok := per[o]
			if !ok {
				g = &agg{patterns: map[string]bool{}}
				per[o] = g
				order = append(order, o)
			}
			g.files++
			g.patterns[co.Rules[idx].Pattern] = true
			if pid, _ := lookup(o); pid >= 0 {
				for _, au := range f.Authors {
					if au == pid {
						g.authored++
						break
					}
				}
			}
		}
	}
	for _, o := range order {
		g := per[o]
		pid, team := lookup(o)
		fnd := OwnerFinding{Owner: o, Person: pid, Files: g.files, Authored: g.authored}
		for p := range g.patterns {
			fnd.Patterns = append(fnd.Patterns, p)
		}
		sort.Strings(fnd.Patterns)
		switch {
		case team:
			fnd.Kind = OwnerTeam
		case pid < 0:
			fnd.Kind = OwnerGhost
		case r.People[pid].Departed:
			fnd.Kind = OwnerDeparted
		case g.authored == 0:
			fnd.Kind = OwnerRubberStamp
		default:
			fnd.Kind = OwnerOK
		}
		if pid >= 0 {
			fnd.Name = r.People[pid].Name
		}
		a.Findings = append(a.Findings, fnd)
	}
	rank := map[string]int{OwnerDeparted: 0, OwnerGhost: 1, OwnerRubberStamp: 2, OwnerTeam: 3, OwnerOK: 4}
	sort.SliceStable(a.Findings, func(i, j int) bool {
		return rank[a.Findings[i].Kind] < rank[a.Findings[j].Kind]
	})

	// Shadow owners: the dominant author of a directory is not a listed owner
	// of any file in it, although individuals (not only teams) are listed.
	// Team membership is unknown, so team-only directories are not flagged.
	for _, d := range dirs {
		top, ok := d.TopOwner()
		if !ok || top.Share < 0.5 || top.Files < 3 || r.People[top.Person].Departed {
			continue
		}
		listed := false
		hasOwners := false
		for _, f := range r.Files {
			if !strings.HasPrefix(f.Path, d.Path) {
				continue
			}
			for _, o := range ownersOf[f.Path] {
				pid, team := lookup(o)
				if team {
					continue
				}
				hasOwners = true
				if pid == top.Person {
					listed = true
					break
				}
			}
			if listed {
				break
			}
		}
		if hasOwners && !listed && !shadowedParent(a.Shadows, d.Path, top.Person) {
			a.Shadows = append(a.Shadows, ShadowOwner{Dir: d.Path, Person: top.Person, Name: r.People[top.Person].Name, Share: top.Share})
		}
	}
	return a
}

func shadowedParent(shadows []ShadowOwner, dir string, person int) bool {
	for _, s := range shadows {
		if s.Person == person && strings.HasPrefix(dir, s.Dir) {
			return true
		}
	}
	return false
}
