// Package codeowners parses GitHub/GitLab-style CODEOWNERS files.
package codeowners

import (
	"bufio"
	"regexp"
	"strings"
)

// Locations searched, in GitHub's order of precedence.
var Locations = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

// Rule is one non-comment line.
type Rule struct {
	Pattern string
	Owners  []string
	Line    int
	re      *regexp.Regexp
}

// File is a parsed CODEOWNERS file. The last matching rule wins.
type File struct {
	Path  string
	Rules []Rule
}

// Parse reads CODEOWNERS content. Invalid patterns are skipped.
func Parse(path string, data []byte) *File {
	f := &File{Path: path}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	ln := 0
	for sc.Scan() {
		ln++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// GitLab sections: [Section] or ^[Section]
		if strings.HasPrefix(line, "[") || strings.HasPrefix(line, "^[") {
			continue
		}
		if i := strings.Index(line, " #"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := splitFields(line)
		if len(fields) == 0 {
			continue
		}
		re, err := compile(fields[0])
		if err != nil {
			continue
		}
		f.Rules = append(f.Rules, Rule{Pattern: fields[0], Owners: fields[1:], Line: ln, re: re})
	}
	return f
}

// splitFields splits on whitespace, honouring backslash-escaped spaces.
func splitFields(s string) []string {
	var out []string
	var cur strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\':
			esc = true
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// Owners returns the owners of path (last matching rule) and the rule index,
// or -1 if no rule matches.
func (f *File) Owners(path string) ([]string, int) {
	for i := len(f.Rules) - 1; i >= 0; i-- {
		if f.Rules[i].re.MatchString(path) {
			return f.Rules[i].Owners, i
		}
	}
	return nil, -1
}

// compile converts a gitignore-style pattern to a regexp matched against
// slash-separated paths relative to the repository root.
func compile(p string) (*regexp.Regexp, error) {
	anchored := strings.HasPrefix(p, "/")
	p = strings.TrimPrefix(p, "/")
	dirOnly := strings.HasSuffix(p, "/")
	p = strings.TrimSuffix(p, "/")
	if strings.Contains(p, "/") {
		anchored = true
	}
	if p == "*" && !dirOnly {
		return regexp.Compile(`^.*$`)
	}
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c == '*' && i+1 < len(p) && p[i+1] == '*':
			// "**/" -> any number of dirs; "/**" at end -> everything inside
			i++
			if i+1 < len(p) && p[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '\\' && i+1 < len(p):
			i++
			b.WriteString(regexp.QuoteMeta(string(p[i])))
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	switch {
	case dirOnly:
		b.WriteString("/.*$")
	case strings.HasSuffix(p, "/*") && !strings.HasSuffix(p, "**"):
		// GitHub: "docs/*" covers docs/x.md but not docs/sub/y.md
		b.WriteString("$")
	default:
		b.WriteString("(?:/.*)?$")
	}
	return regexp.Compile(b.String())
}
