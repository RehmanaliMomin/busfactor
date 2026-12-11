// Package cli wires flags, config, analysis and rendering together.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/analysis"
	"github.com/RehmanaliMomin/busfactor/internal/codeowners"
	"github.com/RehmanaliMomin/busfactor/internal/config"
	"github.com/RehmanaliMomin/busfactor/internal/gitlog"
	"github.com/RehmanaliMomin/busfactor/internal/glob"
	"github.com/RehmanaliMomin/busfactor/internal/report"
	"github.com/RehmanaliMomin/busfactor/internal/roast"
)

// Exit codes.
const (
	ExitOK      = 0
	ExitGate    = 1 // a --fail-under gate failed
	ExitUsage   = 2
	ExitRuntime = 3
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

type flags struct {
	json, serious, noColor, noRenames, includeBots, noDefaultExcludes, noRepoConfig, version, printFacts bool
	html, svg, png, rev, since, asOf, ai, seed, configPath                                               string
	top, maxDirs, depth, minFiles, departed, halfLife, maxCommitFiles, failUnder, jobs                   int
	exclude, include, critical                                                                           multi
}

const usageText = `busfactor - who would break this project if they won the lottery?

Usage:
  busfactor [flags] [path]

Analyses the git history of the repository at path (default ".") and reports
knowledge concentration: the bus factor of the whole repo and of each
directory, code only departed people understood, and stale CODEOWNERS.

Output:
  --json                 print the report as JSON instead of text
  --html FILE            also write a single-file HTML report
  --svg FILE             also write a shareable SVG card
  --png FILE             also write a shareable PNG card
  --serious              no jokes (for reports and managers)
  --no-color             disable colors (NO_COLOR is honoured too)
  --top N                number of risks to show (default 10)
  --max-dirs N           directory rows in the text report (default 30)

Analysis:
  --rev REV              revision to analyse (default HEAD)
  --depth N              directory depth to report (default 2)
  --min-files N          skip directories with fewer files (default 3)
  --departed-months N    no commits for N months = departed (default 6, 0 = off)
  --half-life-days N     recency half-life for changes (default 365, 0 = off)
  --exclude GLOB         skip matching files (repeatable)
  --include GLOB         only analyse matching files (repeatable)
  --no-default-excludes  analyse vendor/, lock files, generated files, images too
  --max-commit-files N   commits touching more files don't add authorship (default 300, 0 = off)
  --no-renames           skip rename detection (faster on huge repos, less accurate)
  --since DATE           only read history after DATE (faster, less accurate)
  --as-of DATE           reference date for "departed" (default: newest commit)
  --include-bots         count bot commits (dependabot, renovate, *[bot], ...)
  --jobs N               parallel git processes (default: number of CPUs, max 16)

CI:
  --fail-under N         exit 1 if bus factor < N (whole repo, or each --critical glob)
  --critical GLOB        path glob to gate on (repeatable), e.g. 'payments/**'

Roasts:
  --ai MODE              none (built-in templates, default) or ollama (local)
  --seed S               pick a different set of template roasts
  --print-ai-facts       print exactly what would be sent to an AI provider, then exit

Config:
  --config FILE          user config (default ~/.config/busfactor/config.yml)
  --no-repo-config       ignore <repo>/.busfactor.yml
  --version              print version

Exit codes: 0 ok, 1 CI gate failed, 2 usage error, 3 runtime error.
`

func parse(args []string, stderr io.Writer) (*flags, []string, *flag.FlagSet, error) {
	f := &flags{}
	fs := flag.NewFlagSet("busfactor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }
	fs.BoolVar(&f.json, "json", false, "")
	fs.BoolVar(&f.serious, "serious", false, "")
	fs.BoolVar(&f.noColor, "no-color", false, "")
	fs.BoolVar(&f.noRenames, "no-renames", false, "")
	fs.BoolVar(&f.includeBots, "include-bots", false, "")
	fs.BoolVar(&f.noDefaultExcludes, "no-default-excludes", false, "")
	fs.BoolVar(&f.noRepoConfig, "no-repo-config", false, "")
	fs.BoolVar(&f.version, "version", false, "")
	fs.BoolVar(&f.printFacts, "print-ai-facts", false, "")
	fs.StringVar(&f.html, "html", "", "")
	fs.StringVar(&f.svg, "svg", "", "")
	fs.StringVar(&f.png, "png", "", "")
	fs.StringVar(&f.rev, "rev", "", "")
	fs.StringVar(&f.since, "since", "", "")
	fs.StringVar(&f.asOf, "as-of", "", "")
	fs.StringVar(&f.ai, "ai", "", "")
	fs.StringVar(&f.seed, "seed", "", "")
	fs.StringVar(&f.configPath, "config", "", "")
	fs.IntVar(&f.top, "top", 10, "")
	fs.IntVar(&f.maxDirs, "max-dirs", 30, "")
	fs.IntVar(&f.depth, "depth", 0, "")
	fs.IntVar(&f.minFiles, "min-files", 0, "")
	fs.IntVar(&f.departed, "departed-months", 0, "")
	fs.IntVar(&f.halfLife, "half-life-days", 0, "")
	fs.IntVar(&f.maxCommitFiles, "max-commit-files", 0, "")
	fs.IntVar(&f.failUnder, "fail-under", 0, "")
	fs.IntVar(&f.jobs, "jobs", 0, "")
	fs.Var(&f.exclude, "exclude", "")
	fs.Var(&f.include, "include", "")
	fs.Var(&f.critical, "critical", "")

	// Allow flags after positional arguments: busfactor . --json
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return nil, nil, nil, err
		}
		rest = fs.Args()
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		rest = rest[1:]
	}
	return f, pos, fs, nil
}

// Run executes the CLI and returns the exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, version string) int {
	f, pos, fs, err := parse(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}
	if err != nil {
		return ExitUsage
	}
	if f.version {
		fmt.Fprintf(stdout, "busfactor %s\n", version)
		return ExitOK
	}
	if len(pos) > 1 {
		fmt.Fprintln(stderr, "busfactor: expected at most one path")
		return ExitUsage
	}
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	set := map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { set[fl.Name] = true })
	code, err := run(ctx, f, set, dir, stdout, stderr, version)
	if err != nil {
		fmt.Fprintf(stderr, "busfactor: %v\n", err)
	}
	return code
}

func run(ctx context.Context, f *flags, set map[string]bool, dir string, stdout, stderr io.Writer, version string) (int, error) {
	if err := gitlog.CheckGit(); err != nil {
		return ExitRuntime, err
	}
	info, err := gitlog.Inspect(ctx, dir, f.rev)
	if err != nil {
		return ExitRuntime, err
	}

	// Config.
	userPath := config.UserPath()
	if f.configPath != "" {
		userPath = f.configPath
	}
	repoPath := ""
	if !f.noRepoConfig && !info.Bare {
		repoPath = filepath.Join(info.Root, ".busfactor.yml")
	}
	cfg, notes, err := config.Load(userPath, repoPath)
	if err != nil {
		return ExitUsage, err
	}
	for _, n := range notes {
		_, _ = fmt.Fprintf(stderr, "busfactor: %s\n", n)
	}
	if set["depth"] {
		cfg.Depth = f.depth
	}
	if set["min-files"] {
		cfg.MinFiles = f.minFiles
	}
	if set["departed-months"] {
		cfg.DepartedMonths = f.departed
	}
	if set["half-life-days"] {
		cfg.HalfLifeDays = f.halfLife
	}
	if set["max-commit-files"] {
		cfg.MaxCommitFiles = f.maxCommitFiles
	}
	if f.serious {
		cfg.Serious = true
	}
	if f.includeBots {
		cfg.IncludeBots = true
	}
	if f.noDefaultExcludes {
		cfg.NoDefaultExcludes = true
	}
	renames := true
	if cfg.Renames != nil {
		renames = *cfg.Renames
	}
	if f.noRenames {
		renames = false
	}
	if set["ai"] {
		switch strings.ToLower(f.ai) {
		case "none", "off", "templates", "":
			cfg.AI.Provider = "none"
		case "ollama":
			cfg.AI.Provider = "ollama"
		case "anthropic", "openai":
			if !strings.EqualFold(cfg.AI.Provider, f.ai) {
				return ExitUsage, fmt.Errorf("cloud AI (%s) can only be enabled in %s (ai.provider), never by flag or repo config", f.ai, userPath)
			}
		default:
			return ExitUsage, fmt.Errorf("--ai %q: want none or ollama", f.ai)
		}
	}
	if cfg.Depth < 1 {
		cfg.Depth = 1
	}

	excl := append([]string{}, cfg.Exclude...)
	excl = append(excl, f.exclude...)
	if !cfg.NoDefaultExcludes {
		excl = append(excl, config.DefaultExcludes...)
	}
	exSet, err := glob.CompileSet(excl)
	if err != nil {
		return ExitUsage, fmt.Errorf("exclude: %w", err)
	}
	inSet, err := glob.CompileSet(append(append([]string{}, cfg.Include...), f.include...))
	if err != nil {
		return ExitUsage, fmt.Errorf("include: %w", err)
	}
	var asOf time.Time
	if f.asOf != "" {
		asOf, err = time.Parse("2006-01-02", f.asOf)
		if err != nil {
			return ExitUsage, fmt.Errorf("--as-of: want YYYY-MM-DD")
		}
	}

	opts := analysis.Options{
		Dir: dir, Rev: f.rev, Renames: renames, Since: f.since, Jobs: f.jobs,
		HalfLife:       time.Duration(cfg.HalfLifeDays) * 24 * time.Hour,
		DepartedAfter:  time.Duration(float64(cfg.DepartedMonths) * 30.44 * 24 * float64(time.Hour)),
		AsOf:           asOf,
		Exclude:        exSet,
		Include:        inSet,
		MaxCommitFiles: cfg.MaxCommitFiles,
		ExtraBots:      cfg.Bots,
		IncludeBots:    cfg.IncludeBots,
	}
	res, err := analysis.Run(ctx, opts)
	if err != nil {
		return ExitRuntime, err
	}
	if len(res.Files) == 0 {
		return ExitRuntime, errors.New("no files with history to analyse (check --include/--exclude)")
	}
	dirs := res.Directories(cfg.Depth, cfg.MinFiles)

	// CODEOWNERS.
	var audit *analysis.OwnersAudit
	for _, loc := range codeowners.Locations {
		data, err := gitlog.ReadFile(ctx, dir, f.rev, loc)
		if err != nil {
			return ExitRuntime, err
		}
		if data != nil {
			audit = res.AuditOwners(codeowners.Parse(loc, data), dirs)
			break
		}
	}

	// Gates.
	var gates []report.GateSpec
	for _, c := range cfg.Critical {
		min := c.Min
		if min == 0 {
			min = max(cfg.FailUnder, f.failUnder, 1)
		}
		gates = append(gates, report.GateSpec{Pattern: c.Path, Min: min})
	}
	failUnder := cfg.FailUnder
	if set["fail-under"] {
		failUnder = f.failUnder
	}
	if len(f.critical) > 0 && failUnder == 0 {
		failUnder = 1
	}
	for _, c := range f.critical {
		gates = append(gates, report.GateSpec{Pattern: c, Min: failUnder})
	}
	if failUnder > 0 && len(gates) == 0 {
		gates = append(gates, report.GateSpec{Pattern: "**", Min: failUnder})
	}

	r, err := report.Build(res, dirs, report.Options{
		Version: version,
		Settings: report.Settings{
			DepartedMonths: cfg.DepartedMonths, HalfLifeDays: cfg.HalfLifeDays, Renames: renames,
			MaxCommitFiles: cfg.MaxCommitFiles, Depth: cfg.Depth, MinFiles: cfg.MinFiles,
		},
		Gates: gates, Owners: audit, MaxRisks: f.top,
	})
	if err != nil {
		return ExitUsage, err
	}
	r.Serious = cfg.Serious

	if f.printFacts {
		facts, err := roast.Facts(r, f.top)
		if err != nil {
			return ExitRuntime, err
		}
		fmt.Fprintf(stdout, "%s\n", facts)
		return ExitOK, nil
	}

	if !r.Serious {
		r.RoastSource = "templates"
		if err := aiRoasts(ctx, cfg.AI, r, f.top, set["ai"], stderr); err != nil {
			fmt.Fprintf(stderr, "busfactor: ai roasts unavailable (%v); using built-in templates\n", err)
		}
		roast.Apply(r, f.seed)
	}

	// Outputs.
	if f.json {
		if err := report.WriteJSON(stdout, r); err != nil {
			return ExitRuntime, err
		}
	} else {
		if err := report.WriteTerminal(stdout, r, report.TermOptions{Color: useColor(stdout, f.noColor), MaxDirs: f.maxDirs}); err != nil {
			return ExitRuntime, err
		}
	}
	writeFile := func(path string, fn func(io.Writer) error) error {
		if path == "" {
			return nil
		}
		fh, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := fn(fh); err != nil {
			_ = fh.Close()
			return err
		}
		if err := fh.Close(); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "busfactor: wrote %s\n", path)
		return nil
	}
	if err := writeFile(f.html, func(w io.Writer) error { return report.WriteHTML(w, r) }); err != nil {
		return ExitRuntime, err
	}
	if err := writeFile(f.svg, func(w io.Writer) error { _, err := io.WriteString(w, report.SVG(r)); return err }); err != nil {
		return ExitRuntime, err
	}
	if err := writeFile(f.png, func(w io.Writer) error { return report.WritePNG(w, r) }); err != nil {
		return ExitRuntime, err
	}
	if len(r.FailedGates()) > 0 {
		return ExitGate, nil
	}
	return ExitOK, nil
}

func aiRoasts(ctx context.Context, ac config.AI, r *report.Report, top int, explicit bool, stderr io.Writer) error {
	p, err := roast.NewProvider(ac)
	if err != nil || p == nil {
		return err
	}
	if o, ok := p.(*roast.Ollama); ok {
		if err := o.Available(ctx); err != nil {
			if explicit {
				return err
			}
			return nil // configured but not running: quietly use templates
		}
	}
	timeout := time.Duration(ac.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := roast.Enhance(ctx, r, p, top); err != nil {
		return err
	}
	r.RoastSource = p.Name()
	return nil
}

func useColor(w io.Writer, disabled bool) bool {
	if disabled || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") == "1" {
		return true
	}
	fh, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := fh.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
