package glob

import "testing"

func TestMatch(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"payments/**", "payments/a.go", true},
		{"payments/**", "payments/x/y/z.go", true},
		{"payments/**", "paymentsx/a.go", false},
		{"payments", "payments/a.go", true},
		{"payments/", "payments/sub/a.go", true},
		{"./payments", "payments/a.go", true},
		{"/payments", "payments/a.go", true},
		{"go.sum", "go.sum", true},
		{"**/go.sum", "a/b/go.sum", true},
		{"**/go.sum", "go.sum", true},
		{"*.go", "main.go", true},
		{"*.go", "cmd/main.go", false},
		{"**/*.go", "cmd/main.go", true},
		{"src/*/handler.go", "src/api/handler.go", true},
		{"src/*/handler.go", "src/api/v1/handler.go", false},
		{"src/**/handler.go", "src/api/v1/handler.go", true},
		{"**/vendor/**", "staging/vendor/x.go", true},
		{"**", "anything/at/all", true},
		{"file?.txt", "file1.txt", true},
		{"[ab].txt", "c.txt", false},
	}
	for _, c := range cases {
		g, err := Compile(c.pat)
		if err != nil {
			t.Fatalf("%s: %v", c.pat, err)
		}
		if got := g.Match(c.path); got != c.want {
			t.Errorf("%q.Match(%q) = %v, want %v", c.pat, c.path, got, c.want)
		}
	}
}

func TestBadPattern(t *testing.T) {
	if _, err := Compile("[unclosed"); err == nil {
		t.Error("expected error")
	}
	if _, err := CompileSet([]string{"ok/**", "["}); err == nil {
		t.Error("expected error from set")
	}
}

func TestSet(t *testing.T) {
	s, err := CompileSet([]string{"a/**", "", "**/*.lock"})
	if err != nil {
		t.Fatal(err)
	}
	if !s.Match("x/y.lock") || !s.Match("a/b") || s.Match("b/c.go") {
		t.Error("set matching wrong")
	}
}
