package identity

import "testing"

func TestMerging(t *testing.T) {
	r := NewResolver(nil, false)
	a1 := r.Resolve("Priya Shah", "priya@corp.test")
	a2 := r.Resolve("priya  shah", "priya.personal@mail.test") // same name, different email
	a3 := r.Resolve("P. Shah", "PRIYA@corp.test")              // same email, different name
	g1 := r.Resolve("Octo Cat", "12345+octocat@users.noreply.github.com")
	g2 := r.Resolve("octocat", "octocat@users.noreply.github.com") // same login
	g3 := r.Resolve("octocat", "octo@elsewhere.test")              // name equals login
	root1 := r.Resolve("root", "root@localhost")
	root2 := r.Resolve("root", "admin@other.test") // generic name must not merge
	bot := r.Resolve("dependabot[bot]", "49699333+dependabot[bot]@users.noreply.github.com")
	ren := r.Resolve("Renovate Bot", "bot@renovateapp.com")

	people, idx := r.People()
	same := func(a, b int) bool { return idx[a] == idx[b] }
	if !same(a1, a2) || !same(a1, a3) {
		t.Error("Priya identities should merge")
	}
	if !same(g1, g2) || !same(g1, g3) {
		t.Error("octocat identities should merge")
	}
	if same(root1, root2) {
		t.Error("generic name 'root' must not merge distinct people")
	}
	if same(a1, g1) {
		t.Error("different people merged")
	}
	if !r.IsBot(bot) || !r.IsBot(ren) || r.IsBot(a1) {
		t.Error("bot classification wrong")
	}
	p := people[idx[a1]]
	if p.Name != "Priya Shah" {
		t.Errorf("display name = %q", p.Name)
	}
	if len(p.Emails) != 2 {
		t.Errorf("emails = %v", p.Emails)
	}
	if lg := people[idx[g1]].Logins; len(lg) != 1 || lg[0] != "octocat" {
		t.Errorf("logins = %v", lg)
	}
}

func TestIncludeBotsAndExtra(t *testing.T) {
	r := NewResolver([]string{"release-robot"}, false)
	if !r.IsBot(r.Resolve("Release Robot", "release-robot@ci.test")) {
		t.Error("extra bot pattern ignored")
	}
	r2 := NewResolver(nil, true)
	if r2.IsBot(r2.Resolve("dependabot[bot]", "x@y.test")) {
		t.Error("includeBots should disable detection")
	}
}

func TestGitHubLogin(t *testing.T) {
	cases := map[string]string{
		"12345+Octo-Cat@users.noreply.github.com": "octo-cat",
		"octocat@users.noreply.github.com":        "octocat",
		"octocat@github.com":                      "",
		"":                                        "",
	}
	for in, want := range cases {
		if got := GitHubLogin(in); got != want {
			t.Errorf("GitHubLogin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFold(t *testing.T) {
	if got := Fold("Tomás Ñúñez"); got != "tomas nunez" {
		t.Errorf("Fold = %q", got)
	}
}
