package analysis

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/codeowners"
	"github.com/RehmanaliMomin/busfactor/internal/glob"
	"github.com/RehmanaliMomin/busfactor/internal/synth"
)

var base = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

func day(n int) time.Time { return base.AddDate(0, 0, n) }

type who struct{ name, email string }

var (
	alice = who{"Alice Archer", "alice@acme.test"}
	bob   = who{"Bob Builder", "bob@acme.test"}
	carol = who{"Carol Coder", "carol@acme.test"}
	dana  = who{"Dana Departed", "dana@acme.test"}
	bot   = who{"dependabot[bot]", "49699333+dependabot[bot]@users.noreply.github.com"}
)

func c(w who, d int, write map[string]string) synth.Commit {
	return synth.Commit{Name: w.name, Email: w.email, When: day(d), Write: write}
}

func scenario(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var cs []synth.Commit
	// Dana writes legacy/ long ago and leaves.
	cs = append(cs, c(dana, 0, map[string]string{
		"legacy/a.go": "a1", "legacy/b.go": "b1", "legacy/c.go": "c1",
	}))
	for i := 1; i <= 5; i++ {
		cs = append(cs, c(dana, i, map[string]string{"legacy/a.go": fmt.Sprintf("a%d", i+1), "legacy/b.go": fmt.Sprintf("b%d", i+1)}))
	}
	// Alice owns payments/.
	cs = append(cs, c(alice, 400, map[string]string{
		"payments/refund.go": "r", "payments/ledger.go": "l", "payments/charge.go": "c",
	}))
	for i := 0; i < 10; i++ {
		cs = append(cs, c(alice, 401+i, map[string]string{
			"payments/refund.go": fmt.Sprint("r", i), "payments/ledger.go": fmt.Sprint("l", i), "payments/charge.go": fmt.Sprint("c", i),
		}))
	}
	// Bob and Carol share api/.
	cs = append(cs, c(bob, 420, map[string]string{"api/x.go": "x", "api/y.go": "y"}))
	cs = append(cs, c(carol, 421, map[string]string{"api/z.go": "z", "api/w.go": "w"}))
	for i := 0; i < 6; i++ {
		cs = append(cs, c(bob, 430+i, map[string]string{"api/x.go": fmt.Sprint("x", i), "api/y.go": fmt.Sprint("y", i)}))
		cs = append(cs, c(carol, 430+i, map[string]string{"api/z.go": fmt.Sprint("z", i), "api/w.go": fmt.Sprint("w", i)}))
	}
	// Bot noise.
	for i := 0; i < 20; i++ {
		cs = append(cs, c(bot, 440+i, map[string]string{"api/x.go": fmt.Sprint("bot", i)}))
	}
	// Alice renames a legacy file (history must follow the rename).
	cs = append(cs, synth.Commit{Name: alice.name, Email: alice.email, When: day(500), Rename: map[string]string{"legacy/c.go": "legacy/c2.go"}})
	// Alice under a second email that only shares her name.
	cs = append(cs, c(who{"Alice Archer", "alice@laptop.local"}, 501, map[string]string{"payments/refund.go": "final"}))
	if err := synth.Build(dir, cs); err != nil {
		t.Fatal(err)
	}
	return dir
}

func run(t *testing.T, dir string, mod func(*Options)) *Result {
	t.Helper()
	o := Options{Dir: dir, Renames: true, DepartedAfter: 180 * 24 * time.Hour}
	if mod != nil {
		mod(&o)
	}
	r, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func byName(r *Result, name string) *Person {
	for _, p := range r.People {
		if p.Name == name {
			return p
		}
	}
	return nil
}

func names(r *Result, ids []int) []string {
	var out []string
	for _, id := range ids {
		out = append(out, r.People[id].Name)
	}
	return out
}

func find(gs []Group, path string) *Group {
	for i := range gs {
		if gs[i].Path == path {
			return &gs[i]
		}
	}
	return nil
}

func TestScenario(t *testing.T) {
	r := run(t, scenario(t), nil)
	if len(r.Files) != 10 {
		t.Fatalf("files = %d, want 10", len(r.Files))
	}
	if r.BotCommits != 20 {
		t.Errorf("bot commits = %d, want 20", r.BotCommits)
	}
	if p := byName(r, "Dana Departed"); p == nil || !p.Departed {
		t.Errorf("Dana should be departed: %+v", p)
	}
	if p := byName(r, "Alice Archer"); p == nil || p.Departed || p.Commits != 13 {
		t.Errorf("Alice merged identities: %+v", p)
	}
	for _, p := range r.People {
		if p.Name == "dependabot[bot]" && p.Commits != 0 {
			t.Errorf("bot counted as human: %+v", p)
		}
	}
	dirs := r.Directories(2, 1)
	pay := find(dirs, "payments/")
	if pay == nil || pay.BusFactor != 1 || names(r, pay.KeyPeople)[0] != "Alice Archer" {
		t.Errorf("payments: %+v", pay)
	}
	leg := find(dirs, "legacy/")
	if leg == nil || leg.BusFactor != 0 || leg.Orphaned != 3 {
		t.Fatalf("legacy: %+v", leg)
	}
	if got := names(r, leg.DepartedOwners); len(got) != 1 || got[0] != "Dana Departed" {
		t.Errorf("legacy departed owners = %v", got)
	}
	api := find(dirs, "api/")
	if api == nil || api.BusFactor != 2 {
		t.Errorf("api: %+v (%v)", api, names(r, api.KeyPeople))
	}
	// Rename followed: Dana created legacy/c2.go.
	for _, f := range r.Files {
		if f.Path == "legacy/c2.go" && r.People[f.Creator].Name != "Dana Departed" {
			t.Errorf("rename not followed: creator %s", r.People[f.Creator].Name)
		}
	}
	all := r.Overall()
	if all.Files != 10 || all.BusFactor != 1 {
		t.Errorf("overall: files=%d bf=%d key=%v orphan=%d", all.Files, all.BusFactor, names(r, all.KeyPeople), all.Orphaned)
	}
}

func TestNoRenames(t *testing.T) {
	r := run(t, scenario(t), func(o *Options) { o.Renames = false })
	for _, f := range r.Files {
		if f.Path == "legacy/c2.go" && r.People[f.Creator].Name != "Alice Archer" {
			t.Errorf("without renames the renamer is the creator, got %s", r.People[f.Creator].Name)
		}
	}
}

func TestExcludeAndDepartedOff(t *testing.T) {
	r := run(t, scenario(t), func(o *Options) {
		o.Exclude = glob.Set{glob.MustCompile("api/**")}
		o.DepartedAfter = 0
	})
	if len(r.Files) != 6 || r.Excluded != 4 {
		t.Fatalf("files=%d excluded=%d", len(r.Files), r.Excluded)
	}
	leg := find(r.Directories(1, 1), "legacy/")
	if leg.BusFactor != 1 {
		t.Errorf("with departure detection off legacy has bus factor 1, got %d", leg.BusFactor)
	}
}

func TestDOAThresholds(t *testing.T) {
	if d := DOA(true, 0, 0); math.Abs(d-4.391) > 1e-9 {
		t.Errorf("DOA creator = %v", d)
	}
	solo := DOA(false, 1, 0)
	if !IsAuthor(solo, solo) {
		t.Error("sole editor should be author")
	}
	// someone with one change on a file with many other changes is not.
	minor := DOA(false, 1, 50)
	major := DOA(true, 50, 1)
	if IsAuthor(minor, major) {
		t.Error("minor contributor should not be author")
	}
}

func TestHalfLifeShiftsOwnership(t *testing.T) {
	dir := t.TempDir()
	var cs []synth.Commit
	cs = append(cs, c(alice, 0, map[string]string{"f.go": "0"}))
	for i := 1; i < 15; i++ {
		cs = append(cs, c(alice, i, map[string]string{"f.go": fmt.Sprint(i)}))
	}
	for i := 0; i < 8; i++ {
		cs = append(cs, c(bob, 1500+i, map[string]string{"f.go": fmt.Sprint("b", i)}))
	}
	if err := synth.Build(dir, cs); err != nil {
		t.Fatal(err)
	}
	noDecay := run(t, dir, func(o *Options) { o.DepartedAfter = 0 })
	if got := names(noDecay, noDecay.Files[0].Authors); len(got) != 1 || got[0] != "Alice Archer" {
		t.Errorf("no decay authors = %v", got)
	}
	decay := run(t, dir, func(o *Options) { o.DepartedAfter = 0; o.HalfLife = 180 * 24 * time.Hour })
	if got := names(decay, decay.Files[0].Authors); len(got) == 0 || got[0] != "Bob Builder" {
		t.Errorf("decay authors = %v", got)
	}
}

func TestCodeOwnersAudit(t *testing.T) {
	r := run(t, scenario(t), nil)
	co := codeowners.Parse("CODEOWNERS", []byte(`
* @acme/platform
/legacy/ dana@acme.test
/payments/ @bob-builder
/api/ @ghosty carol@acme.test
`))
	a := r.AuditOwners(co, r.Directories(1, 1))
	kinds := map[string]string{}
	for _, f := range a.Findings {
		kinds[f.Owner] = f.Kind
	}
	want := map[string]string{
		"dana@acme.test":  OwnerDeparted,
		"@ghosty":         OwnerGhost,
		"@bob-builder":    OwnerRubberStamp,
		"carol@acme.test": OwnerOK,
	}
	for o, k := range want {
		if kinds[o] != k {
			t.Errorf("%s: kind %q, want %q", o, kinds[o], k)
		}
	}
	found := false
	for _, s := range a.Shadows {
		if s.Dir == "payments/" && s.Name == "Alice Archer" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected Alice as shadow owner of payments/: %+v", a.Shadows)
	}
}
