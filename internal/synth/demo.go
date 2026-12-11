package synth

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
)

// The demo repository: "acme-payments", a fictional payments service built by
// a fictional team. Every name here is made up; the demo exists so README
// screenshots and tests never roast a real person.

type demoPerson struct {
	name, email string
	alt         []string // extra "Name <email>" identities (merged via .mailmap or name)
	from, to    int      // active window in days from start
	commits     int
	home        map[string]int // area -> weight
}

// areas: directory -> files
var demoAreas = map[string][]string{
	"payments/refunds":  {"refund.go", "policy.go", "reversal.go", "webhook.go", "refund_test.go", "policy_test.go"},
	"payments/ledger":   {"ledger.go", "entry.go", "balance.go", "ledger_test.go"},
	"payments/checkout": {"checkout.go", "cart.go", "tax.go", "session.go", "checkout_test.go"},
	"legacy/billing":    {"invoice.go", "dunning.go", "proration.go", "export.go", "pdf.go", "cron.go", "invoice_test.go"},
	"infra/terraform":   {"main.tf", "network.tf", "db.tf", "iam.tf", "variables.tf"},
	"infra/k8s":         {"deploy.yaml", "service.yaml", "ingress.yaml", "hpa.yaml"},
	"internal/auth":     {"session.go", "oauth.go", "jwt.go", "middleware.go", "auth_test.go"},
	"api":               {"router.go", "middleware.go", "errors.go"},
	"api/v1":            {"charges.go", "refunds.go", "customers.go", "webhooks.go", "v1_test.go"},
	"web/src":           {"App.tsx", "Checkout.tsx", "Refunds.tsx", "api.ts", "styles.css"},
	"cmd/server":        {"main.go", "config.go", "wire.go"},
	"docs":              {"README.md", "architecture.md", "runbook.md", "onboarding.md"},
	".github/workflows": {"ci.yml", "deploy.yml", "release.yml"},
}

// creators: who creates each area (first commit), and on which day.
var demoCreators = []struct {
	area, who string
	day       int
}{
	{"cmd/server", "Sam Okafor", 0},
	{"api", "Sam Okafor", 2},
	{"docs", "Lena Fischer", 3},
	{"legacy/billing", "Dana Whitfield", 5},
	{"infra/terraform", "Marcus Lee", 8},
	{".github/workflows", "Marcus Lee", 9},
	{"payments/ledger", "Priya Shah", 20},
	{"api/v1", "Sam Okafor", 30},
	{"internal/auth", "Kenji Watanabe", 40},
	{"payments/refunds", "Priya Shah", 60},
	{"payments/checkout", "Tomás Ortega", 90},
	{"web/src", "Aisha Bello", 120},
	{"infra/k8s", "Marcus Lee", 200},
}

var demoPeople = []demoPerson{
	{name: "Priya Shah", email: "priya@acme-payments.example", alt: []string{"priya <priya@Priyas-MacBook-Pro.local>"},
		from: 15, to: 905, commits: 150, home: map[string]int{"payments/refunds": 10, "payments/ledger": 4, "api/v1": 1}},
	{name: "Tomás Ortega", email: "tomas@acme-payments.example", from: 80, to: 908, commits: 110,
		home: map[string]int{"payments/checkout": 8, "payments/ledger": 4, "api/v1": 1, "web/src": 1}},
	{name: "Sam Okafor", email: "sam@acme-payments.example", from: 0, to: 910, commits: 120,
		home: map[string]int{"cmd/server": 6, "api": 3, "api/v1": 2, "docs": 1}},
	{name: "Lena Fischer", email: "lena@acme-payments.example", from: 3, to: 900, commits: 90,
		home: map[string]int{"docs": 4, "api": 4, "api/v1": 5, "web/src": 1}},
	{name: "Kenji Watanabe", email: "kenji@acme-payments.example", alt: []string{"Kenji Watanabe <98765+kenji-w@users.noreply.github.com>"},
		from: 35, to: 895, commits: 85, home: map[string]int{"internal/auth": 8, "api/v1": 3, "api": 2}},
	{name: "Marcus Lee", email: "marcus@acme-payments.example", from: 8, to: 906, commits: 95,
		home: map[string]int{"infra/terraform": 6, "infra/k8s": 5, ".github/workflows": 4}},
	{name: "Aisha Bello", email: "13579+aisha-b@users.noreply.github.com", from: 115, to: 902, commits: 80,
		home: map[string]int{"web/src": 10, "payments/checkout": 1}},
	{name: "Dana Whitfield", email: "4242+dana-w@users.noreply.github.com", alt: []string{"Dana Whitfield <dana@acme-payments.example>"},
		from: 5, to: 480, commits: 70, home: map[string]int{"legacy/billing": 12, "docs": 1}},
	{name: "Morgan Ellis", email: "morgan@acme-payments.example", from: 300, to: 905, commits: 4,
		home: map[string]int{"docs": 1}},
}

// DemoDays is the length of the demo timeline.
const DemoDays = 910

// Demo returns the commits of the demo repository. The history ends around
// end, so "departed" stays meaningful whenever the demo is generated.
func Demo(end time.Time) []Commit {
	start := end.UTC().Truncate(24*time.Hour).Add(9*time.Hour).AddDate(0, 0, -DemoDays)
	rng := rand.New(rand.NewPCG(42, 1337))
	content := map[string]string{}
	var commits []Commit
	type ev struct {
		day int
		c   Commit
	}
	var evs []ev
	at := func(day int) time.Time {
		return start.Add(time.Duration(day)*24*time.Hour + time.Duration(rng.IntN(9*3600)))
	}
	person := map[string]demoPerson{}
	for _, p := range demoPeople {
		person[p.name] = p
	}
	ident := func(p demoPerson, i int) (string, string) {
		if len(p.alt) > 0 && i%4 == 3 {
			alt := p.alt[i%len(p.alt)]
			n := strings.TrimSpace(alt[:strings.Index(alt, "<")])
			e := strings.TrimSuffix(alt[strings.Index(alt, "<")+1:], ">")
			return n, e
		}
		return p.name, p.email
	}
	edit := func(path, who string) string {
		content[path] += fmt.Sprintf("// change by %s #%d\n", strings.Fields(who)[0], len(content[path]))
		return content[path]
	}

	// Scaffolding commits that create each area.
	for _, cr := range demoCreators {
		p := person[cr.who]
		w := map[string]string{}
		for _, f := range demoAreas[cr.area] {
			path := cr.area + "/" + f
			w[path] = edit(path, cr.who)
		}
		evs = append(evs, ev{cr.day, Commit{Name: p.name, Email: p.email, When: at(cr.day), Write: w, Message: "add " + cr.area}})
	}
	// Repo plumbing on day 0.
	evs = append(evs, ev{0, Commit{Name: "Sam Okafor", Email: "sam@acme-payments.example", When: at(0), Message: "initial commit",
		Write: map[string]string{
			"go.mod":   "module example.com/acme-payments\n\ngo 1.26\n",
			"go.sum":   "",
			"Makefile": "build:\n\tgo build ./...\n",
			".mailmap": "Priya Shah <priya@acme-payments.example> priya <priya@Priyas-MacBook-Pro.local>\n",
			".github/CODEOWNERS": strings.Join([]string{
				"# Fictional team, fictional handles.",
				"*                   @acme/platform",
				"/payments/          @priya-shah @tomas-ortega @morgan-ellis",
				"/legacy/            @dana-w",
				"/infra/             @acme/sre",
				"/internal/auth/     @kenji-w",
				"/web/               @aisha-b",
				"/docs/              @old-intern",
				"",
			}, "\n"),
		}}})

	// Regular work.
	for _, p := range demoPeople {
		areas := make([]string, 0, len(p.home))
		for a := range p.home {
			areas = append(areas, a)
		}
		sort.Strings(areas)
		total := 0
		for _, a := range areas {
			total += p.home[a]
		}
		for i := 0; i < p.commits; i++ {
			day := p.from + rng.IntN(p.to-p.from+1)
			pick := rng.IntN(total)
			area := areas[0]
			for _, a := range areas {
				if pick < p.home[a] {
					area = a
					break
				}
				pick -= p.home[a]
			}
			// do not edit an area before it exists
			created := 0
			for _, cr := range demoCreators {
				if cr.area == area {
					created = cr.day
				}
			}
			if day <= created {
				day = created + 1 + rng.IntN(30)
			}
			files := demoAreas[area]
			n := 1 + rng.IntN(3)
			w := map[string]string{}
			for j := 0; j < n; j++ {
				f := area + "/" + files[rng.IntN(len(files))]
				w[f] = "" // filled in chronological order below
			}
			name, email := ident(p, i)
			evs = append(evs, ev{day, Commit{Name: name, Email: email, When: at(day), Write: w,
				Message: fmt.Sprintf("%s: update", area)}})
		}
	}
	// Bots.
	for i := 0; i < 25; i++ {
		day := 30 + i*35
		evs = append(evs, ev{day, Commit{Name: "dependabot[bot]", Email: "49699333+dependabot[bot]@users.noreply.github.com",
			When: at(day), Write: map[string]string{"go.mod": ""}, Message: "build(deps): bump something"}})
	}
	// Someone fixes a typo in legacy after Dana left - not enough to own it.
	evs = append(evs, ev{700, Commit{Name: "Tomás Ortega", Email: "tomas@acme-payments.example", When: at(700),
		Write: map[string]string{"legacy/billing/invoice.go": ""}, Message: "legacy: fix typo"}})

	sort.SliceStable(evs, func(i, j int) bool { return evs[i].c.When.Before(evs[j].c.When) })
	for _, e := range evs {
		c := e.c
		for path, v := range c.Write {
			if v == "" && path != "go.sum" {
				c.Write[path] = edit(path, c.Name)
			}
		}
		commits = append(commits, c)
	}
	return commits
}
