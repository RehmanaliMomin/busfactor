package roast

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/config"
	"github.com/RehmanaliMomin/busfactor/internal/report"
)

func sampleReport() *report.Report {
	return &report.Report{
		Repo:    "acme",
		Overall: report.Summary{BusFactor: 1, KeyPeople: []string{"Priya Shah"}},
		People: []report.PersonRow{
			{Name: "Priya Shah", SoleKeyFor: []string{"a/", "b/", "c/"}},
			{Name: "Dana Whitfield", Departed: true},
			{Name: "Sam Okafor"}, {Name: "Sam Lee"},
		},
		Risks: []report.Risk{
			{Kind: report.RiskSingleOwner, Path: "payments/refunds/", Files: 6, BusFactor: 1, Person: "Priya Shah", Share: 0.94},
			{Kind: report.RiskArchaeological, Path: "legacy/billing/", Files: 7, Person: "Dana Whitfield", Months: 14},
			{Kind: report.RiskSingleOwner, Path: "tools/", Files: 3, BusFactor: 1, Person: "Sam Okafor", Share: 1},
			{Kind: report.RiskConcentrated, Path: "api/", Files: 9, BusFactor: 2, Person: "Sam Lee", Share: 0.8},
			{Kind: report.RiskOwnerDeparted, Path: "/legacy/", Owner: "@dana-w", Person: "Dana Whitfield", Months: 14},
			{Kind: report.RiskOwnerGhost, Path: "/docs/", Owner: "@old-intern"},
			{Kind: report.RiskOwnerStamp, Path: "/payments/", Owner: "@morgan"},
			{Kind: report.RiskShadowOwner, Path: "docs/", Person: "Sam Okafor", Share: 1},
			{Kind: report.RiskOrphaned, Path: "gen/", Files: 4},
		},
	}
}

var placeholder = regexp.MustCompile(`\{[a-z]+\}`)

func TestApplyFillsEverything(t *testing.T) {
	r := sampleReport()
	Apply(r, "")
	if !strings.Contains(r.Headline, "Priya") || !strings.HasPrefix(r.Headline, "Bus factor 1") {
		t.Errorf("headline = %q", r.Headline)
	}
	seen := map[string]bool{}
	for _, rk := range r.Risks {
		if rk.Roast == "" || placeholder.MatchString(rk.Roast) {
			t.Errorf("%s: bad roast %q", rk.Kind, rk.Roast)
		}
		if seen[rk.Roast] {
			t.Errorf("duplicate roast %q", rk.Roast)
		}
		seen[rk.Roast] = true
	}
	if r.Risks[0].Roast != "If Priya wins the lottery, nobody can issue refunds." {
		t.Errorf("refunds roast = %q", r.Risks[0].Roast)
	}
	// "Sam" is ambiguous (two Sams) so the full name is used.
	if !strings.Contains(r.Risks[2].Roast, "Sam Okafor") {
		t.Errorf("ambiguous first name not expanded: %q", r.Risks[2].Roast)
	}
	if !strings.Contains(r.Spotlight, "Priya") {
		t.Errorf("spotlight = %q", r.Spotlight)
	}
}

func TestDeterministicAndSeeded(t *testing.T) {
	a, b, c := sampleReport(), sampleReport(), sampleReport()
	Apply(a, "")
	Apply(b, "")
	Apply(c, "another seed")
	for i := range a.Risks {
		if a.Risks[i].Roast != b.Risks[i].Roast {
			t.Fatal("same seed must give same roasts")
		}
	}
	diff := a.Headline != c.Headline
	for i := range a.Risks {
		diff = diff || a.Risks[i].Roast != c.Risks[i].Roast
	}
	if !diff {
		t.Error("different seed should change at least one line")
	}
}

// Every built-in template, once filled, must pass the same content filter
// applied to AI output.
func TestTemplatesAreSafe(t *testing.T) {
	vars := map[string]string{"name": "Priya", "dir": "payments", "action": "issue refunds", "pct": "90",
		"months": "12", "files": "8", "n": "3", "names": "Priya and Sam", "owner": "@priya", "pattern": "/payments/", "count": "4"}
	var all []string
	for _, hs := range headlines {
		all = append(all, hs...)
	}
	for _, set := range [][]string{singleOwner, archaeological, orphaned, concentrated, ownerDeparted, ownerGhost, ownerStamp, shadowOwner, soleKeyPerson} {
		all = append(all, set...)
	}
	if len(all) < 60 {
		t.Errorf("only %d templates; want a varied set", len(all))
	}
	for _, tmpl := range all {
		line := fill(tmpl, vars)
		if !Safe(line) {
			t.Errorf("template fails content filter: %q", line)
		}
		if placeholder.MatchString(line) {
			t.Errorf("unfilled placeholder: %q", line)
		}
	}
}

func TestSafe(t *testing.T) {
	for _, bad := range []string{"", "Priya is lazy", "he is so dumb", "hit by a bus lol", "line\nbreak", strings.Repeat("x", 300), "<script>"} {
		if Safe(bad) {
			t.Errorf("Safe(%q) = true", bad)
		}
	}
	if !Safe("If Priya wins the lottery, nobody can issue refunds.") {
		t.Error("good line rejected")
	}
}

func TestAction(t *testing.T) {
	cases := map[string]string{"payments/refunds/": "issue refunds", "src/auth/": "log anyone in", "misc/": "touch misc/"}
	for in, want := range cases {
		if got := Action(in); got != want {
			t.Errorf("Action(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFactsArePrivacySafe(t *testing.T) {
	r := sampleReport()
	b, err := Facts(r, 5)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "@acme") || strings.Contains(s, "Shah") {
		t.Errorf("facts leak more than first names: %s", s)
	}
	var fs factSheet
	if err := json.Unmarshal(b, &fs); err != nil || len(fs.Findings) != 5 {
		t.Errorf("facts = %s (%v)", s, err)
	}
}

type fakeProvider struct {
	out string
	err error
	got string
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Generate(_ context.Context, p string) (string, error) {
	f.got = p
	return f.out, f.err
}

func TestEnhance(t *testing.T) {
	r := sampleReport()
	fp := &fakeProvider{out: "Sure! ```json\n" + `{"headline": "Priya is the whole bus.", "lines": {"0": "Refunds run on Priya time.", "1": "Dana is dead to us"}}` + "\n```"}
	if err := Enhance(context.Background(), r, fp, 3); err != nil {
		t.Fatal(err)
	}
	if r.Headline != "Priya is the whole bus." || r.Risks[0].Roast != "Refunds run on Priya time." {
		t.Errorf("ai lines not applied: %q / %q", r.Headline, r.Risks[0].Roast)
	}
	if r.Risks[1].Roast != "" {
		t.Errorf("unsafe AI line accepted: %q", r.Risks[1].Roast)
	}
	Apply(r, "")
	if r.Risks[1].Roast == "" {
		t.Error("templates should fill rejected lines")
	}
	if !strings.Contains(fp.got, "never joke about a person") && !strings.Contains(fp.got, "Never joke about a person") {
		t.Error("prompt is missing the content rules")
	}

	if err := Enhance(context.Background(), sampleReport(), &fakeProvider{err: errors.New("boom")}, 3); err == nil {
		t.Error("expected provider error")
	}
	if err := Enhance(context.Background(), sampleReport(), &fakeProvider{out: "no json here"}, 3); err == nil {
		t.Error("expected parse error")
	}
}

func TestOllamaProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = io.WriteString(w, `{"models":[{"name":"mistral:latest"},{"name":"llama3.2:latest"}]}`)
		case "/api/generate":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["model"] != "llama3.2:latest" || req["stream"] != false {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"response":"{\"headline\":\"Local roast.\",\"lines\":{}}"}`)
		}
	}))
	defer srv.Close()
	p, err := NewProvider(config.AI{Provider: "ollama", OllamaURL: srv.URL, TimeoutSeconds: 2})
	if err != nil {
		t.Fatal(err)
	}
	o := p.(*Ollama)
	if err := o.Available(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := sampleReport()
	if err := Enhance(context.Background(), r, o, 3); err != nil || r.Headline != "Local roast." {
		t.Errorf("err=%v headline=%q", err, r.Headline)
	}
	down := &Ollama{URL: "http://127.0.0.1:1", Client: &http.Client{Timeout: time.Second}}
	if err := down.Available(context.Background()); err == nil {
		t.Error("expected unreachable error")
	}
}

func TestOpenAIProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" || r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "nope", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"headline\":\"Cloud roast.\",\"lines\":{}}"}}]}`)
	}))
	defer srv.Close()
	t.Setenv("OPENAI_API_KEY", "sk-test")
	p, err := NewProvider(config.AI{Provider: "openai", OpenAIBaseURL: srv.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	r := sampleReport()
	if err := Enhance(context.Background(), r, p, 3); err != nil || r.Headline != "Cloud roast." {
		t.Errorf("err=%v headline=%q", err, r.Headline)
	}
}

func TestAnthropicProvider(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "sk-ant-test" && r.Header.Get("Authorization") != "Bearer sk-ant-test" {
			http.Error(w, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"end_turn",
			"content":[{"type":"text","text":"{\"headline\":\"Haiku roast.\",\"lines\":{}}"}],
			"usage":{"input_tokens":10,"output_tokens":10}}`)
	}))
	defer srv.Close()
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	p, err := NewProvider(config.AI{Provider: "anthropic"})
	if err != nil {
		t.Fatal(err)
	}
	a := p.(*Anthropic)
	a.BaseURL = srv.URL
	r := sampleReport()
	if err := Enhance(context.Background(), r, a, 3); err != nil || r.Headline != "Haiku roast." {
		t.Fatalf("err=%v headline=%q", err, r.Headline)
	}
	if body["model"] != "claude-haiku-5-5" {
		t.Errorf("model = %v", body["model"])
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	if _, err := NewProvider(config.AI{Provider: "anthropic"}); err == nil {
		t.Error("expected missing key error")
	}
}
