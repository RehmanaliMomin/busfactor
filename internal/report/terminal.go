package report

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// TermOptions controls terminal rendering.
type TermOptions struct {
	Color   bool
	MaxDirs int // rows in the directory table; 0 = 30
	MaxPpl  int // rows in the people table; 0 = 10
	Width   int // 0 = 100
}

type palette struct{ on bool }

func (p palette) wrap(code, s string) string {
	if !p.on || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (p palette) bold(s string) string   { return p.wrap("1", s) }
func (p palette) dim(s string) string    { return p.wrap("2", s) }
func (p palette) italic(s string) string { return p.wrap("3", s) }
func (p palette) red(s string) string    { return p.wrap("31", s) }
func (p palette) green(s string) string  { return p.wrap("32", s) }
func (p palette) yellow(s string) string { return p.wrap("33", s) }
func (p palette) bus(s string) string    { return p.wrap("1;30;43", s) }

func (p palette) level(bf int, s string) string {
	switch Level(bf) {
	case "critical":
		return p.wrap("1;31", s)
	case "warning":
		return p.wrap("1;33", s)
	default:
		return p.wrap("1;32", s)
	}
}

// WriteTerminal renders the human-readable report.
func WriteTerminal(w io.Writer, r *Report, o TermOptions) error {
	if o.MaxDirs == 0 {
		o.MaxDirs = 30
	}
	if o.MaxPpl == 0 {
		o.MaxPpl = 10
	}
	if o.Width == 0 {
		o.Width = 100
	}
	c := palette{on: o.Color}
	var b strings.Builder
	pf := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	pf("%s %s %s\n", c.bus(" busfactor "), c.bold(r.Repo), c.dim("@ "+r.Head))
	pf("%s\n\n", c.dim(fmt.Sprintf("%s · %s · %s (%d departed) · %s",
		plural(r.Stats.Commits, "commit", "commits"), plural(r.Stats.Files, "file", "files"),
		plural(r.Stats.People, "person", "people"), r.Stats.Departed, elapsed(r.Stats.ElapsedMS))))

	bf := r.Overall.BusFactor
	pf("  %s  %s  %s", c.bold("BUS FACTOR"), c.level(bf, fmt.Sprintf(" %d ", bf)), c.level(bf, strings.ToUpper(r.Overall.Level)))
	if len(r.Overall.KeyPeople) > 0 {
		pf("   %s %s", c.dim("key people:"), strings.Join(limit(r.Overall.KeyPeople, 5), ", "))
	}
	pf("\n")
	if r.Serious {
		pf("  %s\n", wrapText(SeriousSummary(r), o.Width-4, "  "))
	} else if r.Headline != "" {
		pf("  %s\n", c.italic(wrapText(r.Headline, o.Width-4, "  ")))
	}
	if r.Spotlight != "" && !r.Serious {
		pf("  %s\n", c.italic(wrapText(r.Spotlight, o.Width-4, "  ")))
	}
	for _, wn := range r.Warnings {
		pf("  %s %s\n", c.yellow("warning:"), wn)
	}
	pf("\n")

	// Risks.
	if len(r.Risks) > 0 {
		pf("%s\n", c.bold("TOP RISKS"))
		for i, rk := range r.Risks {
			mark := c.red("✖")
			if rk.Kind == RiskConcentrated || rk.Kind == RiskShadowOwner || rk.Kind == RiskOwnerStamp {
				mark = c.yellow("▲")
			}
			pf("  %s %2d. %s\n", mark, i+1, riskSummary(c, rk))
			if !r.Serious && rk.Roast != "" {
				pf("        %s\n", c.dim(c.italic(wrapText(rk.Roast, o.Width-8, "        "))))
			}
		}
		pf("\n")
	} else {
		pf("%s %s\n\n", c.bold("TOP RISKS"), c.green("none found"))
	}

	// Directories.
	if len(r.Directories) > 0 {
		pathW := 12
		for i, d := range r.Directories {
			if i >= o.MaxDirs {
				break
			}
			pathW = max(pathW, min(48, utf8.RuneCountInString(d.Path)+2))
		}
		pf("%s\n", c.bold(fmt.Sprintf("  %-*s %6s %4s  %-28s %s", pathW, "DIRECTORY", "FILES", "BUS", "TOP OWNER", "KEY PEOPLE")))
		for i, d := range r.Directories {
			if i >= o.MaxDirs {
				pf("  %s\n", c.dim(fmt.Sprintf("… %d more (see --json or --html)", len(r.Directories)-o.MaxDirs)))
				break
			}
			owner := "-"
			if d.TopOwner != "" {
				owner = fmt.Sprintf("%s %d%%", trunc(d.TopOwner, 22), int(math.Round(d.TopShare*100)))
				if d.TopOwnerDeparted {
					owner += " *"
				}
			}
			key := strings.Join(limit(d.KeyPeople, 3), ", ")
			if d.BusFactor == 0 && len(d.DepartedOwners) > 0 {
				key = "archaeological site"
			}
			pf("  %-*s %6s %s  %-28s %s\n", pathW, trunc(d.Path, pathW), thousands(d.Files),
				c.level(d.BusFactor, fmt.Sprintf("%4d", d.BusFactor)), padRunes(owner, 28), c.dim(key))
		}
		pf("  %s\n\n", c.dim("* departed: no commits in the last "+fmt.Sprint(r.Settings.DepartedMonths)+" months"))
	}

	// People.
	if len(r.People) > 0 {
		pf("%s\n", c.bold(fmt.Sprintf("  %-28s %6s %6s %8s  %s", "PEOPLE", "FILES", "SHARE", "COMMITS", "LAST COMMIT")))
		for i, p := range r.People {
			if i >= o.MaxPpl {
				pf("  %s\n", c.dim(fmt.Sprintf("… %d more", len(r.People)-o.MaxPpl)))
				break
			}
			last := ago(r.AsOf, p.LastCommit)
			if p.Departed {
				last = c.red(last + " (departed)")
			}
			pf("  %s %6s %5d%% %8s  %s\n", padRunes(trunc(p.Name, 28), 28), thousands(p.FilesAuthored),
				int(math.Round(p.Share*100)), thousands(p.Commits), last)
		}
		pf("\n")
	}

	// CODEOWNERS.
	if co := r.CodeOwners; co != nil {
		cov := 0
		if co.Covered+co.Uncovered > 0 {
			cov = int(math.Round(100 * float64(co.Covered) / float64(co.Covered+co.Uncovered)))
		}
		pf("%s %s\n", c.bold("CODEOWNERS"), c.dim(fmt.Sprintf("%s · %d rules · %d%% of files covered", co.Path, co.Rules, cov)))
		shown := 0
		for _, f := range co.Findings {
			if f.Kind == "ok" {
				continue
			}
			shown++
			label := map[string]string{
				"departed": c.red("departed    "), "ghost": c.red("never seen  "),
				"rubber-stamp": c.yellow("owns nothing"), "team": c.dim("team        "),
			}[f.Kind]
			note := ""
			switch f.Kind {
			case "team":
				note = c.dim("teams can't be verified from git history")
			case "departed":
				note = "matched " + f.Name
			case "rubber-stamp":
				note = fmt.Sprintf("matched %s, authors 0 of %d files", f.Name, f.Files)
			case "ghost":
				note = "no commits found for this handle"
			}
			pf("  %s  %-22s %-30s %s\n", label, trunc(f.Owner, 22), trunc(strings.Join(f.Patterns, " "), 30), note)
		}
		for _, s := range co.Shadows {
			shown++
			pf("  %s  %-22s %-30s %s\n", c.yellow("not listed  "), trunc(s.Name, 22), trunc(s.Dir, 30),
				fmt.Sprintf("authors %d%% of it", int(math.Round(s.Share*100))))
		}
		if shown == 0 {
			pf("  %s\n", c.green("all listed owners are active and author code they own"))
		}
		pf("\n")
	}

	// Gates.
	if len(r.Gates) > 0 {
		pf("%s\n", c.bold("CI GATE"))
		for _, g := range r.Gates {
			status := c.green("PASS")
			if !g.Pass {
				status = c.red("FAIL")
			}
			detail := fmt.Sprintf("bus factor %d (min %d) across %d files", g.BusFactor, g.Min, g.Files)
			if g.Files == 0 {
				detail = "no files matched"
			}
			pf("  %s  %-30s %s", status, g.Pattern, detail)
			if !g.Pass && len(g.KeyPeople) > 0 {
				pf(" %s", c.dim("key: "+strings.Join(limit(g.KeyPeople, 3), ", ")))
			}
			pf("\n")
		}
		pf("\n")
	}
	if r.DormantMonth > 0 {
		pf("%s\n", c.dim(fmt.Sprintf("Note: the last commit was %d months ago; \"departed\" is measured from that commit.", r.DormantMonth)))
	}
	if !r.Serious && r.RoastSource != "" && r.RoastSource != "templates" {
		pf("%s\n", c.dim("roasts by "+r.RoastSource))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// SeriousSummary is the no-jokes headline.
func SeriousSummary(r *Report) string {
	o := r.Overall
	switch {
	case o.BusFactor == 0:
		return fmt.Sprintf("Overall bus factor 0: %.0f%% of files have no active author.", o.OrphanedPct)
	case len(o.KeyPeople) == 0:
		return fmt.Sprintf("Overall bus factor %d.", o.BusFactor)
	default:
		return fmt.Sprintf("Overall bus factor %d: if %s became unavailable, more than half of the files would have no active author.",
			o.BusFactor, joinAnd(limit(o.KeyPeople, 5)))
	}
}

func riskSummary(c palette, rk Risk) string {
	switch rk.Kind {
	case RiskArchaeological:
		return fmt.Sprintf("%s  %s  last understood by %s (%d months ago), %d files",
			c.bold(rk.Path), c.red("bus factor 0"), rk.Person, rk.Months, rk.Files)
	case RiskOrphaned:
		return fmt.Sprintf("%s  %s  no identifiable author, %d files", c.bold(rk.Path), c.red("bus factor 0"), rk.Files)
	case RiskSingleOwner:
		return fmt.Sprintf("%s  %s  %s authors %d%% of %d files", c.bold(rk.Path), c.red("bus factor 1"),
			rk.Person, int(math.Round(rk.Share*100)), rk.Files)
	case RiskConcentrated:
		return fmt.Sprintf("%s  %s  but %s authors %d%% of %d files", c.bold(rk.Path),
			c.yellow(fmt.Sprintf("bus factor %d", rk.BusFactor)), rk.Person, int(math.Round(rk.Share*100)), rk.Files)
	case RiskOwnerDeparted:
		return fmt.Sprintf("%s  CODEOWNERS %s has not committed in %d months", c.bold(rk.Path), rk.Owner, rk.Months)
	case RiskOwnerGhost:
		return fmt.Sprintf("%s  CODEOWNERS %s never committed here", c.bold(rk.Path), rk.Owner)
	case RiskOwnerStamp:
		return fmt.Sprintf("%s  CODEOWNERS %s authors none of these files", c.bold(rk.Path), rk.Owner)
	case RiskShadowOwner:
		return fmt.Sprintf("%s  %s authors %d%% but is not in CODEOWNERS", c.bold(rk.Path), rk.Person, int(math.Round(rk.Share*100)))
	}
	return rk.Message
}

func joinAnd(ns []string) string {
	switch len(ns) {
	case 0:
		return ""
	case 1:
		return ns[0]
	}
	return strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}

func limit(s []string, n int) []string {
	if len(s) > n {
		return append(append([]string{}, s[:n]...), fmt.Sprintf("+%d", len(s)-n))
	}
	return s
}

func trunc(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	if n < 4 {
		return string(rs[:n])
	}
	head := (n - 1) / 2
	tail := n - 1 - head
	return string(rs[:head]) + "…" + string(rs[len(rs)-tail:])
}

func padRunes(s string, n int) string {
	if d := n - utf8.RuneCountInString(stripANSI(s)); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func stripANSI(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '\x1b':
			in = true
		case in && r == 'm':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return s
	}
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}

func elapsed(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("analysed in %dms", ms)
	}
	return fmt.Sprintf("analysed in %.1fs", float64(ms)/1000)
}

func ago(ref, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := ref.Sub(t)
	days := int(d.Hours() / 24)
	switch {
	case days < 1:
		return "today"
	case days < 2:
		return "yesterday"
	case days < 45:
		return fmt.Sprintf("%d days ago", days)
	case days < 548:
		return fmt.Sprintf("%d months ago", int(math.Floor(float64(days)/30.44)))
	default:
		return fmt.Sprintf("%.1f years ago", float64(days)/365.25)
	}
}

func wrapText(s string, width int, indent string) string {
	if width < 20 {
		width = 20
	}
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur != "" && utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(w) > width {
			lines = append(lines, cur)
			cur = w
			continue
		}
		if cur == "" {
			cur = w
		} else {
			cur += " " + w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n"+indent)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return thousands(n) + " " + many
}
