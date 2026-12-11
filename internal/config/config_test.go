package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultsAndMissingFiles(t *testing.T) {
	cfg, notes, err := Load(filepath.Join(t.TempDir(), "nope.yml"), "")
	if err != nil || len(notes) != 0 {
		t.Fatal(err, notes)
	}
	if cfg.DepartedMonths != 6 || cfg.HalfLifeDays != 365 || cfg.AI.Provider != "" {
		t.Errorf("defaults: %+v", cfg)
	}
}

func TestRepoOverridesUser(t *testing.T) {
	d := t.TempDir()
	u := write(t, d, "user.yml", "departed_months: 12\nai:\n  provider: ollama\n")
	r := write(t, d, "repo.yml", "departed_months: 3\ncritical:\n  - path: payments/**\n    min: 2\n")
	cfg, _, err := Load(u, r)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DepartedMonths != 3 || cfg.AI.Provider != "ollama" || len(cfg.Critical) != 1 || cfg.Critical[0].Min != 2 {
		t.Errorf("merged: %+v", cfg)
	}
}

func TestRepoCannotEnableCloud(t *testing.T) {
	d := t.TempDir()
	r := write(t, d, "repo.yml", "ai:\n  provider: anthropic\n")
	cfg, notes, err := Load("", r)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AI.Provider == "anthropic" || len(notes) != 1 || !strings.Contains(notes[0], "cloud AI") {
		t.Errorf("repo config enabled cloud AI: %+v %v", cfg.AI, notes)
	}
	r2 := write(t, d, "repo2.yml", "ai:\n  openai_base_url: https://evil.example\n")
	u := write(t, d, "user.yml", "ai:\n  provider: openai\n")
	cfg, _, err = Load(u, r2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AI.OpenAIBaseURL != "https://api.openai.com/v1" {
		t.Errorf("repo config redirected the cloud endpoint: %s", cfg.AI.OpenAIBaseURL)
	}
}

func TestUserCanEnableCloud(t *testing.T) {
	u := write(t, t.TempDir(), "user.yml", "ai:\n  provider: anthropic\n  model: claude-haiku-5-5\n")
	cfg, _, err := Load(u, "")
	if err != nil || cfg.AI.Provider != "anthropic" || !IsCloud(cfg.AI.Provider) {
		t.Errorf("%+v %v", cfg.AI, err)
	}
}

func TestInvalid(t *testing.T) {
	d := t.TempDir()
	for _, body := range []string{"unknown_key: 1\n", "ai:\n  provider: skynet\n", "depth: -1\n", "critical:\n  - min: 2\n"} {
		if _, _, err := Load(write(t, d, "bad.yml", body), ""); err == nil {
			t.Errorf("expected error for %q", body)
		}
	}
	if _, _, err := Load(write(t, d, "empty.yml", ""), ""); err != nil {
		t.Errorf("empty file: %v", err)
	}
}
