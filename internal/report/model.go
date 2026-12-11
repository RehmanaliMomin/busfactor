// Package report turns analysis results into a presentation model and renders
// it as terminal text, JSON, SVG, PNG or HTML.
package report

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/analysis"
	"github.com/RehmanaliMomin/busfactor/internal/glob"
)

// Risk kinds.
const (
	RiskArchaeological = "archaeological" // bus factor 0, knowledge left with departed people
	RiskOrphaned       = "orphaned"       // bus factor 0, no identifiable author at all
	RiskSingleOwner    = "single-owner"   // bus factor 1
	RiskConcentrated   = "concentrated"   // bus factor >= 2 but one person dominates
	RiskOwnerDeparted  = "codeowners-departed"
	RiskOwnerGhost     = "codeowners-ghost"
	RiskOwnerStamp     = "codeowners-rubber-stamp"
	RiskShadowOwner    = "codeowners-shadow"
)

// Report is the full presentation model. Its JSON form is a stable interface.
type Report struct {
	Tool         string                `json:"tool"`
	Version      string                `json:"version"`
	Repo         string                `json:"repo"`
	Rev          string                `json:"rev"`
	Head         string                `json:"head"`
	GeneratedAt  time.Time             `json:"generated_at"`
	AsOf         time.Time             `json:"as_of"`
	LatestCommit time.Time             `json:"latest_commit"`
	DormantMonth int                   `json:"dormant_months,omitempty"`
	Settings     Settings              `json:"settings"`
	Stats        Stats                 `json:"stats"`
	Overall      Summary               `json:"overall"`
	Headline     string                `json:"headline,omitempty"`
	Spotlight    string                `json:"spotlight,omitempty"`
	Risks        []Risk                `json:"risks"`
	Directories  []Dir                 `json:"directories"`
	People       []PersonRow           `json:"people"`
	CodeOwners   *analysis.OwnersAudit `json:"codeowners,omitempty"`
	Gates        []Gate                `json:"gates,omitempty"`
	Serious      bool                  `json:"serious"`
	RoastSource  string                `json:"roast_source,omitempty"`
	Warnings     []string              `json:"warnings,omitempty"`
}

// Settings echoes the knobs that shaped the numbers.
type Settings struct {
	DepartedMonths int  `json:"departed_months"`
	HalfLifeDays   int  `json:"half_life_days"`
	Renames        bool `json:"renames"`
	MaxCommitFiles int  `json:"max_commit_files"`
	Depth          int  `json:"depth"`
	MinFiles       int  `json:"min_files"`
}

// Stats are raw counts.
type Stats struct {
	Commits    int   `json:"commits"`
	BotCommits int   `json:"bot_commits"`
	Files      int   `json:"files"`
	Excluded   int   `json:"files_excluded"`
	NoHistory  int   `json:"files_without_history"`
	People     int   `json:"people"`
	Active     int   `json:"active_people"`
	Departed   int   `json:"departed_people"`
	ElapsedMS  int64 `json:"elapsed_ms"`
}

// Summary is the repository-wide result.
type Summary struct {
	BusFactor   int      `json:"bus_factor"`
	Level       string   `json:"level"`
	KeyPeople   []string `json:"key_people"`
	OrphanedPct float64  `json:"orphaned_pct"`
}

// Dir is one directory row.
type Dir struct {
	Path             string    `json:"path"`
	Files            int       `json:"files"`
	BusFactor        int       `json:"bus_factor"`
	KeyPeople        []string  `json:"key_people"`
	TopOwner         string    `json:"top_owner,omitempty"`
	TopShare         float64   `json:"top_owner_share"`
	TopOwnerDeparted bool      `json:"top_owner_departed,omitempty"`
	OrphanedPct      float64   `json:"orphaned_pct"`
	DepartedOwners   []string  `json:"departed_owners,omitempty"`
	LastChange       time.Time `json:"last_change"`
}

// Risk is one finding, most severe first.
type Risk struct {
	Kind      string  `json:"kind"`
	Path      string  `json:"path"`
	Files     int     `json:"files,omitempty"`
	BusFactor int     `json:"bus_factor"`
	Person    string  `json:"person,omitempty"`
	Share     float64 `json:"share,omitempty"`
	Months    int     `json:"months_since_last_commit,omitempty"`
	Owner     string  `json:"codeowner,omitempty"`
	Message   string  `json:"message"`
	Roast     string  `json:"roast,omitempty"`
}

// PersonRow is one contributor.
type PersonRow struct {
	Name          string    `json:"name"`
	Commits       int       `json:"commits"`
	FilesAuthored int       `json:"files_authored"`
	Share         float64   `json:"share"`
	LastCommit    time.Time `json:"last_commit"`
	Departed      bool      `json:"departed"`
	MonthsSince   int       `json:"months_since_last_commit"`
	SoleKeyFor    []string  `json:"sole_key_person_for,omitempty"`
}

// Gate is a CI check result.
type Gate struct {
	Pattern   string   `json:"pattern"`
	Min       int      `json:"min"`
	Files     int      `json:"files"`
	BusFactor int      `json:"bus_factor"`
	KeyPeople []string `json:"key_people"`
	Pass      bool     `json:"pass"`
}

// GateSpec requests a CI check.
type GateSpec struct {
	Pattern string
	Min     int
}

// Options for Build.
type Options struct {
	Version  string
	Settings Settings
	Gates    []GateSpec
	Owners   *analysis.OwnersAudit
	MaxRisks int
	Now      time.Time
}

// Level classifies a bus factor.
func Level(bf int) string {
	switch {
	case bf <= 1:
		return "critical"
	case bf == 2:
		return "warning"
	case bf <= 4:
		return "ok"
	default:
		return "healthy"
	}
}

func months(d time.Duration) int { return int(math.Floor(d.Hours() / 24 / 30.44)) }

func pct(f float64) int { return int(math.Round(f * 100)) }

// Build assembles the report. dirs must come from res.Directories.
func Build(res *analysis.Result, dirs []analysis.Group, o Options) (*Report, error) {
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	name := func(id int) string { return res.People[id].Name }
	namesOf := func(ids []int) []string {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			out = append(out, name(id))
		}
		return out
	}
	r := &Report{
		Tool: "busfactor", Version: o.Version,
		Repo: res.Repo.Name, Rev: res.Opts.Rev, Head: short(res.Repo.Head),
		GeneratedAt: now.UTC().Truncate(time.Second), AsOf: res.AsOf, LatestCommit: res.LatestCommit,
		Settings: o.Settings, Warnings: res.Warnings, CodeOwners: o.Owners,
	}
	if r.Rev == "" {
		r.Rev = "HEAD"
	}
	if res.Opts.DepartedAfter > 0 && now.Sub(res.LatestCommit) > res.Opts.DepartedAfter {
		r.DormantMonth = months(now.Sub(res.LatestCommit))
	}
	r.Stats = Stats{
		Commits: res.Commits, BotCommits: res.BotCommits, Files: len(res.Files),
		Excluded: res.Excluded, NoHistory: res.NoHistory, ElapsedMS: res.Elapsed.Milliseconds(),
	}
	for _, p := range res.People {
		if p.Commits == 0 {
			continue
		}
		r.Stats.People++
		if p.Departed {
			r.Stats.Departed++
		} else {
			r.Stats.Active++
		}
	}

	all := res.Overall()
	r.Overall = Summary{
		BusFactor: all.BusFactor, Level: Level(all.BusFactor),
		KeyPeople: namesOf(all.KeyPeople), OrphanedPct: round1(all.OrphanedShare() * 100),
	}

	// Directories.
	sole := map[int][]string{}
	red := redundantDirs(dirs)
	for _, g := range dirs {
		d := Dir{
			Path: g.Path, Files: g.Files, BusFactor: g.BusFactor, KeyPeople: namesOf(g.KeyPeople),
			OrphanedPct: round1(g.OrphanedShare() * 100), DepartedOwners: namesOf(g.DepartedOwners),
			LastChange: time.Unix(g.LastChange, 0).UTC(),
		}
		if top, ok := g.TopOwner(); ok {
			d.TopOwner, d.TopShare = name(top.Person), round3(top.Share)
			d.TopOwnerDeparted = res.People[top.Person].Departed
		}
		if g.BusFactor == 1 && len(g.KeyPeople) == 1 && !red[g.Path] {
			sole[g.KeyPeople[0]] = append(sole[g.KeyPeople[0]], g.Path)
		}
		r.Directories = append(r.Directories, d)
	}

	// People.
	for _, p := range res.People {
		if p.Commits == 0 {
			continue
		}
		row := PersonRow{
			Name: p.Name, Commits: p.Commits, FilesAuthored: p.FilesAuthored,
			LastCommit: p.Last, Departed: p.Departed, MonthsSince: months(res.AsOf.Sub(p.Last)),
			SoleKeyFor: sole[p.ID],
		}
		if len(res.Files) > 0 {
			row.Share = round3(float64(p.FilesAuthored) / float64(len(res.Files)))
		}
		r.People = append(r.People, row)
	}
	sort.SliceStable(r.People, func(i, j int) bool {
		a, b := r.People[i], r.People[j]
		if a.FilesAuthored != b.FilesAuthored {
			return a.FilesAuthored > b.FilesAuthored
		}
		if a.Commits != b.Commits {
			return a.Commits > b.Commits
		}
		return a.Name < b.Name
	})

	r.Risks = buildRisks(res, dirs, o.Owners, name)
	if o.MaxRisks > 0 && len(r.Risks) > o.MaxRisks {
		r.Risks = r.Risks[:o.MaxRisks]
	}

	// Gates.
	for _, gs := range o.Gates {
		g, err := glob.Compile(gs.Pattern)
		if err != nil {
			return nil, fmt.Errorf("critical path %q: %w", gs.Pattern, err)
		}
		files := res.Select(g.Match)
		grp := res.Analyze(gs.Pattern, files)
		r.Gates = append(r.Gates, Gate{
			Pattern: gs.Pattern, Min: gs.Min, Files: grp.Files, BusFactor: grp.BusFactor,
			KeyPeople: namesOf(grp.KeyPeople), Pass: len(files) == 0 || grp.BusFactor >= gs.Min,
		})
	}
	return r, nil
}

// redundantDirs marks directories that add no information to the risk list:
// when an ancestor has the same bus factor and the same key (or departed)
// people, keep only one. If the child holds all of the ancestor's files, the
// child is more specific and the ancestor is dropped; otherwise the child is.
func redundantDirs(dirs []analysis.Group) map[string]bool {
	red := map[string]bool{}
	for _, p := range dirs {
		for _, g := range dirs {
			if p.Path == g.Path || !strings.HasPrefix(g.Path, p.Path) || p.BusFactor != g.BusFactor {
				continue
			}
			if !sameInts(p.KeyPeople, g.KeyPeople) || !sameInts(p.DepartedOwners, g.DepartedOwners) {
				continue
			}
			if p.Files == g.Files {
				red[p.Path] = true
			} else {
				red[g.Path] = true
			}
		}
	}
	return red
}

func sameInts(a, b []int) bool {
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

func buildRisks(res *analysis.Result, dirs []analysis.Group, owners *analysis.OwnersAudit, name func(int) string) []Risk {
	var risks []Risk
	red := redundantDirs(dirs)
	for _, g := range dirs {
		if red[g.Path] {
			continue
		}
		top, hasTop := g.TopOwner()
		switch {
		case g.BusFactor == 0 && len(g.DepartedOwners) > 0:
			p := g.DepartedOwners[0]
			if archAncestor(dirs, red, g, p) {
				continue
			}
			rk := Risk{
				Kind: RiskArchaeological, Path: g.Path, Files: g.Files, Person: name(p),
				Months: months(res.AsOf.Sub(res.People[p].Last)),
			}
			rk.Message = fmt.Sprintf("%s: bus factor 0 - %d%% of %d files were last understood by %s, who has not committed in %d months",
				g.Path, pct(g.OrphanedShare()), g.Files, rk.Person, rk.Months)
			risks = append(risks, rk)
		case g.BusFactor == 0:
			rk := Risk{Kind: RiskOrphaned, Path: g.Path, Files: g.Files}
			rk.Message = fmt.Sprintf("%s: bus factor 0 - %d%% of %d files have no identifiable author (bot-only or bulk-imported history)",
				g.Path, pct(g.OrphanedShare()), g.Files)
			risks = append(risks, rk)
		case g.BusFactor == 1 && hasTop:
			p := g.KeyPeople[0]
			share := 0.0
			for _, ow := range g.Owners {
				if ow.Person == p {
					share = ow.Share
				}
			}
			rk := Risk{Kind: RiskSingleOwner, Path: g.Path, Files: g.Files, BusFactor: 1, Person: name(p), Share: round3(share)}
			rk.Message = fmt.Sprintf("%s: bus factor 1 - %s authors %d%% of %d files", g.Path, rk.Person, pct(share), g.Files)
			risks = append(risks, rk)
		case hasTop && top.Share >= 0.7 && g.Files >= 5 && !res.People[top.Person].Departed:
			rk := Risk{Kind: RiskConcentrated, Path: g.Path, Files: g.Files, BusFactor: g.BusFactor, Person: name(top.Person), Share: round3(top.Share)}
			rk.Message = fmt.Sprintf("%s: bus factor %d, but %s authors %d%% of %d files", g.Path, g.BusFactor, rk.Person, pct(top.Share), g.Files)
			risks = append(risks, rk)
		}
	}
	if owners != nil {
		for _, f := range owners.Findings {
			pat := strings.Join(f.Patterns, " ")
			switch f.Kind {
			case analysis.OwnerDeparted:
				rk := Risk{Kind: RiskOwnerDeparted, Path: pat, Files: f.Files, Owner: f.Owner, Person: f.Name,
					Months: months(res.AsOf.Sub(res.People[f.Person].Last))}
				rk.Message = fmt.Sprintf("CODEOWNERS lists %s for %s (%d files), but %s has not committed in %d months", f.Owner, pat, f.Files, f.Name, rk.Months)
				risks = append(risks, rk)
			case analysis.OwnerGhost:
				rk := Risk{Kind: RiskOwnerGhost, Path: pat, Files: f.Files, Owner: f.Owner}
				rk.Message = fmt.Sprintf("CODEOWNERS lists %s for %s (%d files), but no commits by them were found", f.Owner, pat, f.Files)
				risks = append(risks, rk)
			case analysis.OwnerRubberStamp:
				rk := Risk{Kind: RiskOwnerStamp, Path: pat, Files: f.Files, Owner: f.Owner, Person: f.Name}
				rk.Message = fmt.Sprintf("CODEOWNERS lists %s for %s (%d files), but they author none of them", f.Owner, pat, f.Files)
				risks = append(risks, rk)
			}
		}
		for _, s := range owners.Shadows {
			rk := Risk{Kind: RiskShadowOwner, Path: s.Dir, Person: s.Name, Share: round3(s.Share), BusFactor: -1}
			rk.Message = fmt.Sprintf("%s authors %d%% of %s but is not listed in CODEOWNERS for it", s.Name, pct(s.Share), s.Dir)
			risks = append(risks, rk)
		}
	}
	order := map[string]int{
		RiskArchaeological: 0, RiskOrphaned: 1, RiskSingleOwner: 2, RiskOwnerDeparted: 3,
		RiskOwnerGhost: 4, RiskConcentrated: 5, RiskShadowOwner: 6, RiskOwnerStamp: 7,
	}
	sort.SliceStable(risks, func(i, j int) bool {
		a, b := risks[i], risks[j]
		if order[a.Kind] != order[b.Kind] {
			return order[a.Kind] < order[b.Kind]
		}
		if a.Files != b.Files {
			return a.Files > b.Files
		}
		return a.Path < b.Path
	})
	return risks
}

// archAncestor reports whether a reported ancestor of g is already an
// archaeological site led by the same departed person.
func archAncestor(dirs []analysis.Group, red map[string]bool, g analysis.Group, person int) bool {
	for _, p := range dirs {
		if p.Path != g.Path && strings.HasPrefix(g.Path, p.Path) && !red[p.Path] &&
			p.BusFactor == 0 && len(p.DepartedOwners) > 0 && p.DepartedOwners[0] == person {
			return true
		}
	}
	return false
}

func short(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }
func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

// FailedGates returns gates that did not pass.
func (r *Report) FailedGates() []Gate {
	var out []Gate
	for _, g := range r.Gates {
		if !g.Pass {
			out = append(out, g)
		}
	}
	return out
}
