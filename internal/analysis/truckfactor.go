package analysis

import (
	"sort"
	"strings"
)

// Owner is a person's share of the files in a group.
type Owner struct {
	Person int
	Files  int     // files in the group this person authors
	Share  float64 // Files / group size
}

// Group summarises knowledge concentration for a set of files.
type Group struct {
	Path      string // directory ("" = whole repo) or glob
	Files     int
	BusFactor int
	// KeyPeople are the people removed by the greedy algorithm, in order: if
	// all of them left, more than half the files would have no active author.
	KeyPeople []int
	// Orphaned is the number of files with no active author right now.
	Orphaned int
	// Owners sorted by number of authored files (includes departed people).
	Owners []Owner
	// DepartedOwners are departed people who are the only authors of at
	// least one orphaned file in the group.
	DepartedOwners []int
	LastChange     int64
}

// TopOwner returns the largest owner, if any.
func (g *Group) TopOwner() (Owner, bool) {
	if len(g.Owners) == 0 {
		return Owner{Person: -1}, false
	}
	return g.Owners[0], true
}

// OrphanedShare is the fraction of files with no active author.
func (g *Group) OrphanedShare() float64 {
	if g.Files == 0 {
		return 0
	}
	return float64(g.Orphaned) / float64(g.Files)
}

// Analyze computes the truck factor of a set of files with the greedy
// algorithm of Avelino et al. (2016): repeatedly remove the author who authors
// the most files until more than 50% of files have no remaining author. The
// number removed is the truck (bus) factor. Departed people are removed up
// front, so code that only departed people understood counts as orphaned and
// can drive the bus factor to 0.
func (r *Result) Analyze(path string, files []*File) Group {
	g := Group{Path: path, Files: len(files)}
	if len(files) == 0 {
		return g
	}
	activeCount := make([]int, len(files))
	authored := map[int]int{}
	departedSole := map[int]bool{}
	for i, f := range files {
		if f.LastChange.Unix() > g.LastChange {
			g.LastChange = f.LastChange.Unix()
		}
		for _, a := range f.Authors {
			authored[a]++
			if r.Active(a) {
				activeCount[i]++
			}
		}
		if activeCount[i] == 0 {
			g.Orphaned++
			for _, a := range f.Authors {
				departedSole[a] = true
			}
		}
	}
	for p, n := range authored {
		g.Owners = append(g.Owners, Owner{Person: p, Files: n, Share: float64(n) / float64(len(files))})
	}
	sort.Slice(g.Owners, func(i, j int) bool {
		a, b := g.Owners[i], g.Owners[j]
		if a.Files != b.Files {
			return a.Files > b.Files
		}
		return r.People[a.Person].Name < r.People[b.Person].Name
	})
	for _, o := range g.Owners {
		if departedSole[o.Person] {
			g.DepartedOwners = append(g.DepartedOwners, o.Person)
		}
	}

	orphaned := g.Orphaned
	if orphaned*2 > len(files) {
		return g // bus factor 0: already more than half abandoned
	}
	// Index files per active author.
	byAuthor := map[int][]int{}
	for i, f := range files {
		for _, a := range f.Authors {
			if r.Active(a) {
				byAuthor[a] = append(byAuthor[a], i)
			}
		}
	}
	for _, o := range g.Owners { // already sorted by coverage desc
		if !r.Active(o.Person) {
			continue
		}
		g.BusFactor++
		g.KeyPeople = append(g.KeyPeople, o.Person)
		for _, fi := range byAuthor[o.Person] {
			activeCount[fi]--
			if activeCount[fi] == 0 {
				orphaned++
			}
		}
		if orphaned*2 > len(files) {
			break
		}
	}
	return g
}

// Overall analyses every file.
func (r *Result) Overall() Group { return r.Analyze("", r.Files) }

// Directories returns a group for every directory up to maxDepth (1 = top
// level) containing at least minFiles analysed files, sorted by path.
func (r *Result) Directories(maxDepth, minFiles int) []Group {
	buckets := map[string][]*File{}
	for _, f := range r.Files {
		parts := strings.Split(f.Path, "/")
		for d := 1; d < len(parts) && d <= maxDepth; d++ {
			dir := strings.Join(parts[:d], "/") + "/"
			buckets[dir] = append(buckets[dir], f)
		}
	}
	dirs := make([]string, 0, len(buckets))
	for d, fs := range buckets {
		if len(fs) >= minFiles {
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)
	out := make([]Group, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, r.Analyze(d, buckets[d]))
	}
	return out
}

// Select returns the files whose path satisfies match.
func (r *Result) Select(match func(string) bool) []*File {
	var out []*File
	for _, f := range r.Files {
		if match(f.Path) {
			out = append(out, f)
		}
	}
	return out
}
