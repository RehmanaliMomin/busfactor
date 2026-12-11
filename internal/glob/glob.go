// Package glob implements path globs with `**` support:
//
//	"*"    matches any run of characters except '/'
//	"?"    matches one character except '/'
//	"[..]" is a character class (as in path.Match)
//	"**"   matches zero or more whole path segments
//
// A pattern without wildcards also matches everything below it, so
// "payments" and "payments/" behave like "payments/**".
package glob

import (
	"path"
	"strings"
)

// Pattern is a compiled glob.
type Pattern struct {
	raw  string
	segs []string
}

// Compile validates and compiles a glob.
func Compile(p string) (Pattern, error) {
	raw := p
	p = strings.TrimPrefix(strings.TrimSpace(p), "./")
	p = strings.TrimPrefix(p, "/")
	if strings.HasSuffix(p, "/") || !hasMeta(p) {
		p = strings.TrimSuffix(p, "/")
		if p == "" {
			p = "**"
		} else {
			p += "/**"
		}
	}
	segs := strings.Split(p, "/")
	for _, s := range segs {
		if s == "**" {
			continue
		}
		if _, err := path.Match(s, ""); err != nil {
			return Pattern{}, err
		}
	}
	return Pattern{raw: raw, segs: segs}, nil
}

// MustCompile is Compile that panics; for tests and constants.
func MustCompile(p string) Pattern {
	g, err := Compile(p)
	if err != nil {
		panic(err)
	}
	return g
}

// String returns the pattern as given by the user.
func (g Pattern) String() string { return g.raw }

// Match reports whether the slash-separated path matches.
func (g Pattern) Match(name string) bool {
	return matchSegs(g.segs, strings.Split(name, "/"))
}

func matchSegs(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			rest := pat[1:]
			if len(rest) == 0 {
				return true
			}
			for i := 0; i <= len(name); i++ {
				if matchSegs(rest, name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		ok, _ := path.Match(pat[0], name[0])
		if !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

func hasMeta(s string) bool { return strings.ContainsAny(s, "*?[") }

// Set is a list of patterns; it matches if any pattern matches.
type Set []Pattern

// CompileSet compiles many patterns.
func CompileSet(ps []string) (Set, error) {
	var s Set
	for _, p := range ps {
		if strings.TrimSpace(p) == "" {
			continue
		}
		g, err := Compile(p)
		if err != nil {
			return nil, err
		}
		s = append(s, g)
	}
	return s, nil
}

// Match reports whether any pattern matches name.
func (s Set) Match(name string) bool {
	for _, g := range s {
		if g.Match(name) {
			return true
		}
	}
	return false
}
