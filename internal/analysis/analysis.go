// Package analysis turns git history into knowledge-concentration metrics.
package analysis

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/gitlog"
	"github.com/RehmanaliMomin/busfactor/internal/glob"
	"github.com/RehmanaliMomin/busfactor/internal/identity"
)

// Options configures an analysis run.
type Options struct {
	Dir     string
	Rev     string
	Renames bool
	Since   string
	Jobs    int // parallel git processes (0 = auto)

	// HalfLife for recency decay of change counts; 0 disables decay.
	HalfLife time.Duration
	// DepartedAfter: people with no commits for this long are considered gone.
	DepartedAfter time.Duration
	// AsOf is the reference time; zero means "time of the newest commit".
	AsOf time.Time
	// Exclude/Include filter which files at Rev are analysed.
	Exclude glob.Set
	Include glob.Set
	// MaxCommitFiles: commits touching more files than this (mass reformat,
	// license header sweep, vendoring) still establish who created a file but
	// do not add to anyone's change count. 0 disables the limit.
	MaxCommitFiles int

	ExtraBots   []string
	IncludeBots bool
}

// Person is a merged contributor with activity stats.
type Person struct {
	ID       int       `json:"-"`
	Name     string    `json:"name"`
	Logins   []string  `json:"github_logins,omitempty"`
	Emails   []string  `json:"-"` // never serialised: stays on this machine
	Commits  int       `json:"commits"`
	First    time.Time `json:"first_commit"`
	Last     time.Time `json:"last_commit"`
	Departed bool      `json:"departed"`
	// FilesAuthored is the number of analysed files this person is an author of.
	FilesAuthored int `json:"files_authored"`
}

// File is an analysed file at Rev.
type File struct {
	Path       string
	Authors    []int // person ids that pass the DOA author threshold, by DOA desc
	Creator    int
	Changes    int // raw number of commits touching the file
	LastChange time.Time
}

// Result is the outcome of Run.
type Result struct {
	Repo         gitlog.RepoInfo
	AsOf         time.Time
	LatestCommit time.Time
	Commits      int
	BotCommits   int
	People       []*Person
	Files        []*File
	NoHistory    int // files at Rev that never showed up in the walked history
	Excluded     int
	Elapsed      time.Duration
	Warnings     []string
	Opts         Options
}

type authAcc struct {
	pair int32
	w    float64
	n    int32
}

type fileAcc struct {
	authors   []authAcc
	total     float64
	firstTime int64
	firstPair int32
	raw       int32
	lastTime  int64
}

func (fa *fileAcc) add(pair int32, w float64) {
	for i := range fa.authors {
		if fa.authors[i].pair == pair {
			fa.authors[i].w += w
			fa.authors[i].n++
			fa.total += w
			return
		}
	}
	fa.authors = append(fa.authors, authAcc{pair: pair, w: w, n: 1})
	fa.total += w
}

type pairStat struct {
	commits     int
	first, last int64
}

// Run executes the analysis.
func Run(ctx context.Context, opts Options) (*Result, error) {
	start := time.Now()
	if err := gitlog.CheckGit(); err != nil {
		return nil, err
	}
	info, err := gitlog.Inspect(ctx, opts.Dir, opts.Rev)
	if err != nil {
		return nil, err
	}
	res := &Result{Repo: info, Opts: opts}
	if info.Shallow {
		res.Warnings = append(res.Warnings, "shallow clone: history is truncated, results under-count past contributors (run `git fetch --unshallow`)")
	}
	all, err := gitlog.ListFiles(ctx, opts.Dir, opts.Rev)
	if err != nil {
		return nil, err
	}
	files := make(map[string]*fileAcc, len(all))
	for _, f := range all {
		if opts.Exclude.Match(f) || (len(opts.Include) > 0 && !opts.Include.Match(f)) {
			res.Excluded++
			continue
		}
		files[f] = &fileAcc{firstPair: -1}
	}

	resolver := identity.NewResolver(opts.ExtraBots, opts.IncludeBots)
	var pstats []pairStat
	alias := map[string]string{}
	resolve := func(p string) string {
		for i := 0; i < 64; i++ {
			next, ok := alias[p]
			if !ok {
				return p
			}
			p = next
		}
		return p
	}

	var t0 int64
	haveT0 := false
	hl := opts.HalfLife.Seconds()
	weight := func(t int64) float64 {
		if hl <= 0 {
			return 1
		}
		return math.Exp2(float64(t-t0) / hl)
	}
	var latest int64
	touched := make([]*fileAcc, 0, 64)

	err = gitlog.Stream(ctx, gitlog.Options{Dir: opts.Dir, Rev: opts.Rev, Renames: opts.Renames, Since: opts.Since, Jobs: opts.Jobs}, func(c *gitlog.Commit) error {
		pid := resolver.Resolve(c.Name, c.Email)
		if pid == len(pstats) {
			pstats = append(pstats, pairStat{first: c.Time, last: c.Time})
		}
		// Renames are recorded even for bot commits so paths stay connected.
		touched = touched[:0]
		for i := range c.Files {
			fc := &c.Files[i]
			cur := resolve(fc.Path)
			if fc.OldPath != "" && fc.OldPath != fc.Path {
				if _, tracked := files[cur]; tracked {
					alias[fc.OldPath] = cur
				}
			}
			if fa, ok := files[cur]; ok {
				touched = append(touched, fa)
			}
		}
		if resolver.IsBot(pid) {
			res.BotCommits++
			return nil
		}
		res.Commits++
		ps := &pstats[pid]
		ps.commits++
		if c.Time < ps.first {
			ps.first = c.Time
		}
		if c.Time > ps.last {
			ps.last = c.Time
		}
		if c.Time > latest {
			latest = c.Time
		}
		if !haveT0 {
			t0, haveT0 = c.Time, true
		}
		big := opts.MaxCommitFiles > 0 && len(touched) > opts.MaxCommitFiles
		w := weight(c.Time)
		for _, fa := range touched {
			fa.raw++
			if fa.firstPair < 0 || c.Time <= fa.firstTime {
				fa.firstTime, fa.firstPair = c.Time, int32(pid)
			}
			if c.Time > fa.lastTime {
				fa.lastTime = c.Time
			}
			if !big {
				fa.add(int32(pid), w)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Reference time.
	res.LatestCommit = time.Unix(latest, 0).UTC()
	ref := opts.AsOf
	if ref.IsZero() {
		ref = res.LatestCommit
	}
	res.AsOf = ref
	scale := 1.0
	if hl > 0 && haveT0 {
		scale = math.Exp2(float64(t0-ref.Unix()) / hl)
	}

	// People.
	idPeople, pairToPerson := resolver.People()
	people := make([]*Person, len(idPeople))
	for i, ip := range idPeople {
		p := &Person{ID: i, Name: ip.Name, Logins: ip.Logins, Emails: ip.Emails}
		var first, last int64
		for _, pair := range ip.Pairs {
			if resolver.IsBot(pair) {
				continue
			}
			ps := pstats[pair]
			p.Commits += ps.commits
			if ps.commits > 0 && (first == 0 || ps.first < first) {
				first = ps.first
			}
			if ps.last > last {
				last = ps.last
			}
		}
		if p.Commits > 0 {
			p.First, p.Last = time.Unix(first, 0).UTC(), time.Unix(last, 0).UTC()
			p.Departed = opts.DepartedAfter > 0 && ref.Sub(p.Last) > opts.DepartedAfter
		}
		people[i] = p
	}

	// Files.
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	type pd struct {
		person int
		dl     float64
		doa    float64
	}
	var buf []pd
	for _, path := range paths {
		fa := files[path]
		if fa.firstPair < 0 {
			res.NoHistory++
			continue
		}
		f := &File{Path: path, Changes: int(fa.raw), LastChange: time.Unix(fa.lastTime, 0).UTC()}
		f.Creator = pairToPerson[fa.firstPair]
		buf = buf[:0]
		for _, a := range fa.authors {
			pid := pairToPerson[a.pair]
			found := false
			for i := range buf {
				if buf[i].person == pid {
					buf[i].dl += a.w
					found = true
					break
				}
			}
			if !found {
				buf = append(buf, pd{person: pid, dl: a.w})
			}
		}
		// The creator is a candidate even if all their changes were in a
		// mass commit.
		hasCreator := false
		for i := range buf {
			if buf[i].person == f.Creator {
				hasCreator = true
			}
		}
		if !hasCreator && !idPeople[f.Creator].Bot {
			buf = append(buf, pd{person: f.Creator})
		}
		total := fa.total * scale
		maxDOA := 0.0
		for i := range buf {
			dl := buf[i].dl * scale
			buf[i].doa = DOA(buf[i].person == f.Creator, dl, math.Max(0, total-dl))
			if buf[i].doa > maxDOA {
				maxDOA = buf[i].doa
			}
		}
		sort.Slice(buf, func(i, j int) bool {
			if buf[i].doa != buf[j].doa {
				return buf[i].doa > buf[j].doa
			}
			return buf[i].person < buf[j].person
		})
		for _, b := range buf {
			if idPeople[b.person].Bot {
				continue
			}
			if IsAuthor(b.doa, maxDOA) {
				f.Authors = append(f.Authors, b.person)
				people[b.person].FilesAuthored++
			}
		}
		res.Files = append(res.Files, f)
	}
	if res.NoHistory > 0 && len(res.Files) == 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%d files have no history in the walked range", res.NoHistory))
	}
	// Drop people with no human commits (pure bots).
	res.People = people
	res.Elapsed = time.Since(start)
	return res, nil
}

// Active returns whether person id is still around.
func (r *Result) Active(id int) bool { return !r.People[id].Departed }
