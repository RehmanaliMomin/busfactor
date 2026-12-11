package codeowners

import (
	"reflect"
	"testing"
)

const sample = `
# comment
*                 @org/everyone
*.js              @js-owner
/build/logs/      @logs
docs/*            docs@example.test
apps/             @apps
/scripts/         @scripts # trailing comment
**/testdata/**    @tests
src/my\ dir/      @spacey
/payments/refunds @refunds
[Section]
/empty/
`

func TestOwners(t *testing.T) {
	f := Parse("CODEOWNERS", []byte(sample))
	cases := map[string][]string{
		"README.md":                {"@org/everyone"},
		"web/app.js":               {"@js-owner"},
		"build/logs/today.log":     {"@logs"},
		"build/logs/deep/x.log":    {"@logs"},
		"x/build/logs/today.log":   {"@org/everyone"}, // anchored
		"docs/intro.md":            {"docs@example.test"},
		"docs/sub/deep.md":         {"@org/everyone"}, // docs/* is not recursive
		"apps/a.go":                {"@apps"},
		"nested/apps/b.go":         {"@apps"}, // unanchored dir
		"scripts/run.sh":           {"@scripts"},
		"pkg/testdata/f.txt":       {"@tests"},
		"src/my dir/f.go":          {"@spacey"},
		"payments/refunds/r.go":    {"@refunds"},
		"payments/refunds":         {"@refunds"},
		"payments/refundsextra.go": {"@org/everyone"},
		"empty/x":                  {},
	}
	for path, want := range cases {
		got, _ := f.Owners(path)
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Owners(%q) = %v, want %v", path, got, want)
		}
	}
	if len(f.Rules) != 10 {
		t.Errorf("rules = %d", len(f.Rules))
	}
}
