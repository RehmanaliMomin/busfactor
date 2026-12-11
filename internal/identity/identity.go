// Package identity merges the many (name, email) pairs a human accumulates in
// git history into a single person, and recognises bots.
//
// Merging happens in layers:
//  1. git applies .mailmap for us (we read %aN/%aE).
//  2. Pairs that share an email address (case-insensitive) are merged.
//  3. Pairs that share a normalised name are merged, unless the name is generic
//     ("root", "Your Name", ...).
//  4. GitHub noreply addresses (12345+octocat@users.noreply.github.com) are
//     reduced to their login, so they merge with octocat@users.noreply... and
//     with a commit whose author name is literally "octocat".
package identity

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Fold lower-cases s and strips diacritics: "Tomás" -> "tomas".
func Fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

// Pair is a raw identity as it appears in git log after .mailmap.
type Pair struct {
	Name  string
	Email string
}

// Person is a merged human (or bot).
type Person struct {
	ID       int
	Name     string   // display name: the most used name variant
	Emails   []string // all known emails, lower-cased, sorted
	Logins   []string // GitHub logins derived from noreply emails
	Names    []string // all name variants
	Bot      bool
	Pairs    []int // pair ids
	nameUses map[string]int
}

// Resolver assigns stable ids to pairs during streaming and merges them later.
type Resolver struct {
	pairs     []Pair
	pairUses  []int
	pairIndex map[Pair]int
	parent    []int // union-find over pair ids
	keys      map[string]int
	botRules  []string
	noBots    bool
	isBot     []bool
}

// DefaultBotPatterns are case-insensitive substrings that mark an author as a bot.
var DefaultBotPatterns = []string{
	"[bot]", "dependabot", "renovate", "github-actions", "greenkeeper",
	"snyk-bot", "pre-commit-ci", "mergify", "imgbot", "allcontributors",
	"all-contributors", "semantic-release-bot", "k8s-ci-robot", "codecov",
	"deepsource-autofix", "gitlab-bot", "copilot-swe-agent", "transifex-integration",
	"weblate", "crowdin-bot", "pyup-bot", "whitesource", "mend-bolt",
}

// NewResolver creates a resolver. extraBots are additional substrings; if
// includeBots is true nothing is classified as a bot.
func NewResolver(extraBots []string, includeBots bool) *Resolver {
	rules := append([]string{}, DefaultBotPatterns...)
	for _, b := range extraBots {
		if b = strings.ToLower(strings.TrimSpace(b)); b != "" {
			rules = append(rules, b)
		}
	}
	return &Resolver{
		pairIndex: map[Pair]int{},
		keys:      map[string]int{},
		botRules:  rules,
		noBots:    includeBots,
	}
}

// Resolve returns the pair id for (name, email), registering it if new.
func (r *Resolver) Resolve(name, email string) int {
	p := Pair{Name: strings.Join(strings.Fields(name), " "), Email: strings.TrimSpace(email)}
	if id, ok := r.pairIndex[p]; ok {
		r.pairUses[id]++
		return id
	}
	id := len(r.pairs)
	r.pairs = append(r.pairs, p)
	r.pairUses = append(r.pairUses, 1)
	r.parent = append(r.parent, id)
	r.pairIndex[p] = id
	r.isBot = append(r.isBot, !r.noBots && r.matchBot(p))
	for _, k := range keysFor(p) {
		if other, ok := r.keys[k]; ok {
			r.union(id, other)
		} else {
			r.keys[k] = id
		}
	}
	return id
}

// IsBot reports whether the pair id was classified as a bot.
func (r *Resolver) IsBot(id int) bool { return r.isBot[id] }

func (r *Resolver) matchBot(p Pair) bool {
	n, e := strings.ToLower(p.Name), strings.ToLower(p.Email)
	for _, rule := range r.botRules {
		if strings.Contains(n, rule) || strings.Contains(e, rule) {
			return true
		}
	}
	return strings.HasSuffix(n, " bot") || strings.HasSuffix(n, "-bot") || strings.HasPrefix(e, "bot@")
}

func (r *Resolver) find(x int) int {
	for r.parent[x] != x {
		r.parent[x] = r.parent[r.parent[x]]
		x = r.parent[x]
	}
	return x
}

func (r *Resolver) union(a, b int) {
	ra, rb := r.find(a), r.find(b)
	if ra == rb {
		return
	}
	if ra < rb {
		r.parent[rb] = ra
	} else {
		r.parent[ra] = rb
	}
}

// People merges all pairs and returns the people plus a pair-id -> person index.
func (r *Resolver) People() ([]*Person, []int) {
	byRoot := map[int]*Person{}
	var order []int
	for id := range r.pairs {
		root := r.find(id)
		p, ok := byRoot[root]
		if !ok {
			p = &Person{nameUses: map[string]int{}}
			byRoot[root] = p
			order = append(order, root)
		}
		p.Pairs = append(p.Pairs, id)
		pr := r.pairs[id]
		p.nameUses[pr.Name] += r.pairUses[id]
		if r.isBot[id] {
			p.Bot = true
		}
	}
	sort.Ints(order)
	people := make([]*Person, 0, len(order))
	index := make([]int, len(r.pairs))
	for i, root := range order {
		p := byRoot[root]
		p.ID = i
		emails := map[string]bool{}
		logins := map[string]bool{}
		for _, id := range p.Pairs {
			index[id] = i
			e := strings.ToLower(r.pairs[id].Email)
			if e != "" {
				emails[e] = true
			}
			if l := GitHubLogin(e); l != "" {
				logins[l] = true
			}
		}
		p.Emails = sortedKeys(emails)
		p.Logins = sortedKeys(logins)
		p.Name, p.Names = pickName(p.nameUses)
		p.nameUses = nil
		people = append(people, p)
	}
	return people, index
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// pickName chooses the display name: most used, preferring names that look
// like full names over handles, then lexical order for determinism.
func pickName(uses map[string]int) (string, []string) {
	names := make([]string, 0, len(uses))
	for n := range uses {
		names = append(names, n)
	}
	score := func(n string) int {
		s := uses[n] * 4
		if strings.Contains(n, " ") {
			s += 3 // looks like a real name
		}
		if strings.ToLower(n) != n {
			s++ // capitalised
		}
		if strings.Contains(n, ".") {
			s-- // initials
		}
		if n == "" || isGenericName(normName(n)) {
			s -= 1 << 20
		}
		return s
	}
	sort.Slice(names, func(i, j int) bool {
		si, sj := score(names[i]), score(names[j])
		if si != sj {
			return si > sj
		}
		return names[i] < names[j]
	})
	if len(names) == 0 || names[0] == "" {
		return "(unknown)", names
	}
	return names[0], names
}

var noreplyRe = regexp.MustCompile(`^(?:\d+\+)?([^@]+)@users\.noreply\.github\.com$`)

// GitHubLogin extracts the login from a GitHub noreply email, or "".
func GitHubLogin(email string) string {
	m := noreplyRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(email)))
	if m == nil {
		return ""
	}
	return m[1]
}

func keysFor(p Pair) []string {
	var keys []string
	e := strings.ToLower(p.Email)
	if login := GitHubLogin(e); login != "" {
		keys = append(keys, "gh:"+login)
	} else if e != "" && !isGenericEmail(e) {
		keys = append(keys, "e:"+e)
	}
	if n := normName(p.Name); n != "" && !isGenericName(n) {
		keys = append(keys, "n:"+n)
		// A bare handle used as author name ("octocat") matches the GitHub login.
		if !strings.Contains(n, " ") {
			keys = append(keys, "gh:"+n)
		}
	}
	return keys
}

// normName lower-cases, folds whitespace and strips punctuation/diacritic-free
// variants so "Priya  Shah" and "priya shah" merge.
func normName(s string) string {
	var b strings.Builder
	space := false
	for _, r := range Fold(strings.TrimSpace(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.':
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

var genericNames = map[string]bool{
	"root": true, "admin": true, "administrator": true, "user": true, "unknown": true,
	"ubuntu": true, "ec2-user": true, "git": true, "github": true, "gitlab": true,
	"dev": true, "developer": true, "test": true, "tester": true, "your name": true,
	"no name": true, "noname": true, "localhost": true, "build": true, "builder": true,
	"jenkins": true, "ci": true, "travis": true, "system": true, "server": true,
	"anonymous": true, "nobody": true, "default": true, "me": true, "author": true,
}

func isGenericName(n string) bool { return genericNames[n] || len(n) < 2 }

func isGenericEmail(e string) bool {
	if !strings.Contains(e, "@") {
		return true
	}
	for _, s := range []string{"localhost", "(none)", "@example.com", "noreply@github.com", "you@", "root@", "user@"} {
		if strings.Contains(e, s) {
			return true
		}
	}
	return false
}
