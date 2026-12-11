package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/report"
	"github.com/RehmanaliMomin/busfactor/internal/synth"
)

var demo string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "busfactor-e2e")
	if err != nil {
		panic(err)
	}
	// Never read the developer's real config during tests.
	_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "xdg"))
	_ = os.Unsetenv("NO_COLOR")
	_ = os.Unsetenv("FORCE_COLOR")
	demo = filepath.Join(tmp, "acme-payments")
	if err := synth.Build(demo, synth.Demo(time.Now())); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, "test")
	return code, out.String(), errb.String()
}

func TestDefaultReport(t *testing.T) {
	code, out, errs := runCLI(t, demo)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{
		"BUS FACTOR", "TOP RISKS", "legacy/billing/", "archaeological site",
		"If Priya wins the lottery, nobody can issue refunds.",
		"CODEOWNERS", "@dana-w", "@old-intern", "PEOPLE",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("colors written to a non-terminal")
	}
	if strings.Contains(out, "dependabot") {
		t.Error("bot listed as a person")
	}
}

func TestJSON(t *testing.T) {
	code, out, errs := runCLI(t, "--json", demo)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	var r report.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Repo != "acme-payments" || r.Stats.Files == 0 || r.Stats.BotCommits == 0 || r.Overall.BusFactor < 1 {
		t.Errorf("summary: %+v %+v", r.Overall, r.Stats)
	}
	kinds := map[string]bool{}
	for _, rk := range r.Risks {
		kinds[rk.Kind+" "+rk.Path] = true
	}
	for _, want := range []string{"archaeological legacy/billing/", "single-owner payments/refunds/"} {
		if !kinds[want] {
			t.Errorf("missing risk %q in %v", want, kinds)
		}
	}
	if r.CodeOwners == nil {
		t.Fatal("no CODEOWNERS audit")
	}
	got := map[string]string{}
	for _, f := range r.CodeOwners.Findings {
		got[f.Owner] = f.Kind
	}
	want := map[string]string{"@dana-w": "departed", "@old-intern": "ghost", "@morgan-ellis": "rubber-stamp",
		"@acme/platform": "team", "@priya-shah": "ok", "@tomas-ortega": "ok", "@kenji-w": "ok", "@aisha-b": "ok"}
	for o, k := range want {
		if got[o] != k {
			t.Errorf("CODEOWNERS %s = %q, want %q", o, got[o], k)
		}
	}
	// Priya's two identities (.mailmap) are one person; nobody's email leaks.
	n := 0
	for _, p := range r.People {
		if strings.Contains(p.Name, "riya") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Priya appears %d times", n)
	}
	if strings.Contains(out, "acme-payments.example") || strings.Contains(out, "noreply") {
		t.Error("JSON contains email addresses")
	}
}

func TestSerious(t *testing.T) {
	code, out, _ := runCLI(t, demo, "--serious")
	if code != ExitOK {
		t.Fatal(code)
	}
	if strings.Contains(out, "lottery") || strings.Contains(out, "Archaeological site:") {
		t.Error("serious mode contains jokes")
	}
	if !strings.Contains(out, "Overall bus factor") {
		t.Error("serious summary missing")
	}
}

func TestGate(t *testing.T) {
	code, out, _ := runCLI(t, demo, "--fail-under", "2", "--critical", "payments/refunds/**", "--critical", "payments/ledger")
	if code != ExitGate {
		t.Fatalf("exit %d, want %d", code, ExitGate)
	}
	if !strings.Contains(out, "FAIL  payments/refunds/**") || !strings.Contains(out, "PASS  payments/ledger") {
		t.Errorf("gate output:\n%s", out)
	}
	code, _, _ = runCLI(t, demo, "--fail-under", "1")
	if code != ExitOK {
		t.Errorf("whole-repo gate with min 1 should pass, got %d", code)
	}
	code, _, _ = runCLI(t, demo, "--critical", "no/such/dir/**", "--fail-under", "5")
	if code != ExitOK {
		t.Errorf("gate on no files should pass, got %d", code)
	}
}

func TestRepoConfigGate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	cs := synth.Demo(time.Now())
	cs = append(cs, synth.Commit{Name: "Sam Okafor", Email: "sam@acme-payments.example", When: time.Now(),
		Write: map[string]string{".busfactor.yml": "critical:\n  - path: legacy/**\n    min: 1\n"}})
	if err := synth.Build(dir, cs); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runCLI(t, dir)
	if code != ExitGate || !strings.Contains(out, "FAIL  legacy/**") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if code, _, _ := runCLI(t, dir, "--no-repo-config"); code != ExitOK {
		t.Errorf("--no-repo-config: exit %d", code)
	}
}

func TestArtifacts(t *testing.T) {
	d := t.TempDir()
	html, svg, pngf := filepath.Join(d, "r.html"), filepath.Join(d, "c.svg"), filepath.Join(d, "c.png")
	code, _, errs := runCLI(t, demo, "--html", html, "--svg", svg, "--png", pngf)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	h, _ := os.ReadFile(html)
	if !bytes.Contains(h, []byte("<title>busfactor · acme-payments</title>")) || !bytes.Contains(h, []byte("<svg")) {
		t.Error("html incomplete")
	}
	if bytes.Contains(h, []byte(`src="http`)) || bytes.Contains(h, []byte("url(http")) || bytes.Contains(h, []byte("<link")) {
		t.Error("html should be self-contained")
	}
	s, _ := os.ReadFile(svg)
	dec := xml.NewDecoder(bytes.NewReader(s))
	for {
		if _, err := dec.Token(); err != nil {
			if err.Error() != "EOF" {
				t.Errorf("svg is not well-formed XML: %v", err)
			}
			break
		}
	}
	f, err := os.Open(pngf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
		t.Errorf("png size %v", b)
	}
}

func TestFlagsAndErrors(t *testing.T) {
	if code, out, _ := runCLI(t, "--version"); code != 0 || !strings.Contains(out, "busfactor test") {
		t.Errorf("version: %d %q", code, out)
	}
	if code, _, _ := runCLI(t, demo, "--no-color", "--top", "2"); code != 0 {
		t.Errorf("flags after path: %d", code)
	}
	if code, _, errs := runCLI(t, demo, "--ai", "anthropic"); code != ExitUsage || !strings.Contains(errs, "can only be enabled") {
		t.Errorf("cloud AI by flag must be refused: %d %s", code, errs)
	}
	if code, _, _ := runCLI(t, t.TempDir()); code != ExitRuntime {
		t.Errorf("non-repo: %d", code)
	}
	if code, _, _ := runCLI(t, "--bogus"); code != ExitUsage {
		t.Errorf("bad flag: %d", code)
	}
	if code, _, _ := runCLI(t, "a", "b"); code != ExitUsage {
		t.Errorf("two paths: %d", code)
	}
	if code, _, _ := runCLI(t, demo, "--as-of", "yesterday"); code != ExitUsage {
		t.Errorf("bad date: %d", code)
	}
	if code, _, _ := runCLI(t, demo, "--include", "nothing/**"); code != ExitRuntime {
		t.Errorf("empty selection: %d", code)
	}
}

func TestPrintAIFacts(t *testing.T) {
	code, out, _ := runCLI(t, demo, "--print-ai-facts")
	if code != 0 {
		t.Fatal(code)
	}
	if !strings.Contains(out, `"findings"`) || strings.Contains(out, "@acme-payments.example") || strings.Contains(out, "change by") {
		t.Errorf("facts:\n%s", out)
	}
}

func TestOllamaNotRunningFallsBack(t *testing.T) {
	cfgDir := t.TempDir()
	cfg := filepath.Join(cfgDir, "config.yml")
	if err := os.WriteFile(cfg, []byte("ai:\n  provider: ollama\n  ollama_url: http://127.0.0.1:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runCLI(t, demo, "--config", cfg)
	if code != 0 || !strings.Contains(out, "lottery") || errs != "" {
		t.Errorf("configured-but-absent ollama should silently use templates: %d %q", code, errs)
	}
	code, _, errs = runCLI(t, demo, "--config", cfg, "--ai", "ollama")
	if code != 0 || !strings.Contains(errs, "using built-in templates") {
		t.Errorf("explicit --ai ollama should warn: %d %q", code, errs)
	}
}
