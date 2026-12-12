package roast

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/RehmanaliMomin/busfactor/internal/config"
	"github.com/RehmanaliMomin/busfactor/internal/report"
)

// Provider generates text from a prompt.
type Provider interface {
	Name() string
	Generate(ctx context.Context, prompt string) (string, error)
}

// NewProvider returns the provider configured in cfg, or nil for templates.
func NewProvider(cfg config.AI) (Provider, error) {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	switch strings.ToLower(cfg.Provider) {
	case "", "none", "off", "templates":
		return nil, nil
	case "ollama":
		u := cfg.OllamaURL
		if u == "" {
			u = "http://localhost:11434"
		}
		return &Ollama{URL: strings.TrimRight(u, "/"), Model: cfg.Model, Client: &http.Client{Timeout: timeout}}, nil
	case "anthropic":
		env := cfg.APIKeyEnv
		if env == "" {
			env = "ANTHROPIC_API_KEY"
		}
		key := os.Getenv(env)
		if key == "" {
			return nil, fmt.Errorf("ai.provider anthropic: %s is not set", env)
		}
		model := cfg.Model
		if model == "" {
			model = "claude-haiku-5-5"
		}
		return &Anthropic{Key: key, Model: model, Timeout: timeout}, nil
	case "openai":
		env := cfg.APIKeyEnv
		if env == "" {
			env = "OPENAI_API_KEY"
		}
		key := os.Getenv(env)
		if key == "" {
			return nil, fmt.Errorf("ai.provider openai: %s is not set", env)
		}
		model := cfg.Model
		if model == "" {
			model = "gpt-6-luna"
		}
		base := cfg.OpenAIBaseURL
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return &OpenAI{BaseURL: strings.TrimRight(base, "/"), Key: key, Model: model, Client: &http.Client{Timeout: timeout}}, nil
	}
	return nil, fmt.Errorf("unknown ai provider %q", cfg.Provider)
}

// Ollama talks to a local Ollama server.
type Ollama struct {
	URL    string
	Model  string
	Client *http.Client
}

// Name implements Provider.
func (o *Ollama) Name() string { return "ollama:" + o.Model }

// Available checks the server quickly and picks a model if none is set.
func (o *Ollama) Available(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, o.URL+"/api/tags", nil)
	resp, err := o.Client.Do(req)
	if err != nil {
		return fmt.Errorf("ollama not reachable at %s", o.URL)
	}
	defer func() { _ = resp.Body.Close() }()
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return fmt.Errorf("ollama: %w", err)
	}
	if len(tags.Models) == 0 {
		return errors.New("ollama has no models pulled (try `ollama pull llama3.2`)")
	}
	if o.Model == "" {
		o.Model = tags.Models[0].Name
		for _, m := range tags.Models {
			if strings.HasPrefix(m.Name, "llama3") {
				o.Model = m.Name
				break
			}
		}
		return nil
	}
	for _, m := range tags.Models {
		if m.Name == o.Model || strings.TrimSuffix(m.Name, ":latest") == o.Model {
			return nil
		}
	}
	return fmt.Errorf("ollama model %q not pulled", o.Model)
}

// Generate implements Provider.
func (o *Ollama) Generate(ctx context.Context, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": o.Model, "prompt": prompt, "stream": false, "format": "json",
		"options": map[string]any{"temperature": 0.9},
	})
	var out struct {
		Response string `json:"response"`
		Error    string `json:"error"`
	}
	if err := postJSON(ctx, o.Client, o.URL+"/api/generate", nil, body, &out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", errors.New(out.Error)
	}
	return out.Response, nil
}

// OpenAI uses the chat completions API (or any compatible endpoint).
type OpenAI struct {
	BaseURL, Key, Model string
	Client              *http.Client
}

// Name implements Provider.
func (o *OpenAI) Name() string { return "openai:" + o.Model }

// Generate implements Provider.
func (o *OpenAI) Generate(ctx context.Context, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model":           o.Model,
		"messages":        []map[string]string{{"role": "user", "content": prompt}},
		"response_format": map[string]string{"type": "json_object"},
	})
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	hdr := map[string]string{"Authorization": "Bearer " + o.Key}
	if err := postJSON(ctx, o.Client, o.BaseURL+"/chat/completions", hdr, body, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", errors.New("openai: empty response")
	}
	return out.Choices[0].Message.Content, nil
}

// Anthropic uses the official Anthropic Go SDK.
type Anthropic struct {
	Key, Model string
	Timeout    time.Duration
	BaseURL    string // tests only
}

// Name implements Provider.
func (a *Anthropic) Name() string { return "anthropic:" + a.Model }

// Generate implements Provider.
func (a *Anthropic) Generate(ctx context.Context, prompt string) (string, error) {
	opts := []option.RequestOption{option.WithAPIKey(a.Key), option.WithMaxRetries(1)}
	if a.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(a.BaseURL))
	}
	client := anthropic.NewClient(opts...)
	msg, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        a.Model,
		MaxTokens:    2048,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt))},
	})
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return "", fmt.Errorf("anthropic: HTTP %d", apiErr.StatusCode)
		}
		return "", fmt.Errorf("anthropic: %w", err)
	}
	if msg.StopReason == "refusal" {
		return "", errors.New("anthropic: model declined")
	}
	var sb strings.Builder
	for _, block := range msg.Content {
		if tb, ok := block.AsAny().(anthropic.TextBlock); ok {
			sb.WriteString(tb.Text)
		}
	}
	return sb.String(), nil
}

func postJSON(ctx context.Context, c *http.Client, url string, hdr map[string]string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return json.Unmarshal(data, out)
}

// fact is the only information sent to an AI provider: names, directory
// paths and numbers. Never source code, file contents, emails or commit
// messages.
type fact struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Path     string `json:"path,omitempty"`
	Person   string `json:"person,omitempty"`
	Pct      int    `json:"percent,omitempty"`
	Months   int    `json:"months_since_last_commit,omitempty"`
	Files    int    `json:"files,omitempty"`
	BusFac   int    `json:"bus_factor"`
	Owner    string `json:"codeowner,omitempty"`
	Breaking string `json:"what_breaks,omitempty"`
}

type factSheet struct {
	Repo      string   `json:"repo"`
	BusFactor int      `json:"overall_bus_factor"`
	KeyPeople []string `json:"key_people"`
	Dormant   int      `json:"months_since_any_commit,omitempty"`
	Findings  []fact   `json:"findings"`
}

// Facts builds the aggregate fact sheet for a report (exported for tests and
// for --ai-preview).
func Facts(r *report.Report, maxFindings int) ([]byte, error) {
	nm := NewNamer(r)
	fs := factSheet{Repo: r.Repo, BusFactor: r.Overall.BusFactor, Dormant: r.DormantMonth}
	for _, k := range r.Overall.KeyPeople {
		fs.KeyPeople = append(fs.KeyPeople, nm.Short(k))
	}
	for i, rk := range r.Risks {
		if i >= maxFindings {
			break
		}
		f := fact{ID: strconv.Itoa(i), Kind: rk.Kind, Path: rk.Path, Person: nm.Short(rk.Person),
			Pct: int(math.Round(rk.Share * 100)), Months: rk.Months, Files: rk.Files, BusFac: rk.BusFactor, Owner: rk.Owner}
		if a := Action(rk.Path); !strings.HasPrefix(a, "touch ") {
			f.Breaking = a
		}
		fs.Findings = append(fs.Findings, f)
	}
	return json.MarshalIndent(fs, "", "  ")
}

const promptTmpl = `You write short, good-natured one-line jokes for "busfactor", a command-line tool that reports which parts of a code repository depend on a single person (the "bus factor": how many people could win the lottery and quit before a project stalls).

Rules:
- Joke about the situation (knowledge concentrated in one person, code nobody understands anymore, stale CODEOWNERS entries). Never joke about a person's appearance, age, gender, ethnicity, nationality, religion, health, intelligence, competence or any personal trait.
- No profanity, no slurs, no violence, injury or death jokes, nothing mean-spirited. Lottery wins, vacations, sabbaticals, hibernation and archaeology are good themes.
- Each line at most 140 characters, plain text, no emojis, no hashtags.
- Use the names, paths and numbers exactly as given. Do not invent facts or people.

Finding kinds: archaeological = only people who left understood it; single-owner = one person; concentrated = one person dominates; codeowners-departed / codeowners-ghost / codeowners-rubber-stamp = CODEOWNERS problems; codeowners-shadow = real owner missing from CODEOWNERS; orphaned = no identifiable author.

Facts (JSON):
%s

Reply with only a JSON object of this shape, one line per finding id:
{"headline": "<joke about the overall bus factor>", "lines": {"0": "<joke>", "1": "<joke>"}}`

// Enhance asks p for roasts and stores the safe ones in r. Lines that fail
// validation are left empty so templates fill them in.
func Enhance(ctx context.Context, r *report.Report, p Provider, maxFindings int) error {
	facts, err := Facts(r, maxFindings)
	if err != nil {
		return err
	}
	raw, err := p.Generate(ctx, fmt.Sprintf(promptTmpl, facts))
	if err != nil {
		return err
	}
	var out struct {
		Headline string            `json:"headline"`
		Lines    map[string]string `json:"lines"`
	}
	if err := json.Unmarshal([]byte(extractJSON(raw)), &out); err != nil {
		return fmt.Errorf("%s returned unparseable output", p.Name())
	}
	used := 0
	if Safe(out.Headline) {
		r.Headline = clean(out.Headline)
		used++
	}
	for i := range r.Risks {
		if i >= maxFindings {
			break
		}
		if l, ok := out.Lines[strconv.Itoa(i)]; ok && Safe(l) {
			r.Risks[i].Roast = clean(l)
			used++
		}
	}
	if used == 0 {
		return fmt.Errorf("%s returned nothing usable", p.Name())
	}
	return nil
}

func extractJSON(s string) string {
	i, j := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}')
	if i < 0 || j < i {
		return s
	}
	return s[i : j+1]
}

func clean(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"“”")
	return strings.TrimSpace(s)
}

var blocked = regexp.MustCompile(`(?i)\b(die[sd]?|dying|dead|death|kill(ed|s)?|murder|funeral|corpse|coffin|grave|hit by|run over|ugly|fat|stupid|idiot|dumb|moron|retard\w*|lazy|incompetent|useless|hate|sexy?|drunk|fuck\w*|shit\w*|damn|bitch\w*|ass(hole)?|crap|gay|cancer|disease|sick)\b`)

// Safe reports whether an AI-generated line passes the content rules.
func Safe(s string) bool {
	s = clean(s)
	if s == "" || len(s) > 200 || strings.ContainsAny(s, "\n\r<>`") {
		return false
	}
	return !blocked.MatchString(s)
}
