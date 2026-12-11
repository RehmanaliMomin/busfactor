// Package config loads busfactor settings from YAML.
//
// Two files are read, later ones overriding earlier ones:
//
//  1. the user config: $XDG_CONFIG_HOME/busfactor/config.yml (default ~/.config/busfactor/config.yml)
//  2. the repository config: <repo>/.busfactor.yml
//
// Cloud AI providers can only be enabled from the user config. A repository
// you cloned must never be able to make busfactor send data off your machine.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Critical is a CI gate: files matching Path must have bus factor >= Min.
type Critical struct {
	Path string `yaml:"path"`
	Min  int    `yaml:"min"`
}

// AI configures roast generation.
type AI struct {
	// Provider: "" / "none" (built-in templates), "ollama", "anthropic", "openai".
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
	// TimeoutSeconds bounds the whole AI call; on timeout templates are used.
	TimeoutSeconds int    `yaml:"timeout_seconds"`
	OllamaURL      string `yaml:"ollama_url"`
	OpenAIBaseURL  string `yaml:"openai_base_url"`
	// APIKeyEnv overrides which environment variable holds the API key.
	APIKeyEnv string `yaml:"api_key_env"`
}

// Config holds every tunable.
type Config struct {
	DepartedMonths    int        `yaml:"departed_months"`
	HalfLifeDays      int        `yaml:"half_life_days"`
	Depth             int        `yaml:"depth"`
	MinFiles          int        `yaml:"min_files"`
	Exclude           []string   `yaml:"exclude"`
	Include           []string   `yaml:"include"`
	NoDefaultExcludes bool       `yaml:"no_default_excludes"`
	MaxCommitFiles    int        `yaml:"max_commit_files"`
	Renames           *bool      `yaml:"renames"`
	Bots              []string   `yaml:"bots"`
	IncludeBots       bool       `yaml:"include_bots"`
	Serious           bool       `yaml:"serious"`
	FailUnder         int        `yaml:"fail_under"`
	Critical          []Critical `yaml:"critical"`
	AI                AI         `yaml:"ai"`
}

// DefaultExcludes skip vendored, generated, lock and binary files, which
// carry no knowledge worth protecting.
var DefaultExcludes = []string{
	"vendor/**", "**/vendor/**", "**/node_modules/**", "third_party/**",
	"**/go.sum", "**/*.lock", "**/package-lock.json", "**/pnpm-lock.yaml", "**/yarn.lock",
	"**/*.min.js", "**/*.min.css", "**/*.map", "**/*.pb.go", "**/*_pb2.py",
	"**/zz_generated*", "**/*.generated.*", "**/*.snap",
	"**/*.png", "**/*.jpg", "**/*.jpeg", "**/*.gif", "**/*.ico", "**/*.pdf",
	"**/*.woff", "**/*.woff2", "**/*.ttf", "**/*.eot", "**/*.zip", "**/*.gz", "**/*.jar",
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		DepartedMonths: 6,
		HalfLifeDays:   365,
		Depth:          2,
		MinFiles:       3,
		MaxCommitFiles: 300,
		AI: AI{
			TimeoutSeconds: 10,
			OllamaURL:      "http://localhost:11434",
			OpenAIBaseURL:  "https://api.openai.com/v1",
		},
	}
}

// UserPath returns the user config location.
func UserPath() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "busfactor", "config.yml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "busfactor", "config.yml")
}

// Load reads the user config (if userPath != "") then the repository config
// (if repoPath != ""). Missing files are fine.
func Load(userPath, repoPath string) (Config, []string, error) {
	cfg := Default()
	var notes []string
	if userPath != "" {
		if err := merge(&cfg, userPath); err != nil {
			return cfg, notes, err
		}
	}
	if repoPath != "" {
		before := cfg.AI
		if err := merge(&cfg, repoPath); err != nil {
			return cfg, notes, err
		}
		if IsCloud(cfg.AI.Provider) && !IsCloud(before.Provider) {
			notes = append(notes, fmt.Sprintf("ignoring ai.provider %q from %s: cloud AI can only be enabled in %s", cfg.AI.Provider, filepath.Base(repoPath), UserPath()))
			cfg.AI = before
		} else if cfg.AI.OpenAIBaseURL != before.OpenAIBaseURL || cfg.AI.APIKeyEnv != before.APIKeyEnv {
			notes = append(notes, "ignoring ai endpoint/key settings from repository config")
			cfg.AI.OpenAIBaseURL, cfg.AI.APIKeyEnv = before.OpenAIBaseURL, before.APIKeyEnv
		}
	}
	return cfg, notes, cfg.Validate()
}

func merge(cfg *Config, path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// IsCloud reports whether provider sends data off the machine.
func IsCloud(provider string) bool {
	switch strings.ToLower(provider) {
	case "anthropic", "openai":
		return true
	}
	return false
}

// Validate checks values.
func (c *Config) Validate() error {
	switch strings.ToLower(c.AI.Provider) {
	case "", "none", "off", "templates", "ollama", "anthropic", "openai":
	default:
		return fmt.Errorf("ai.provider %q: want none, ollama, anthropic or openai", c.AI.Provider)
	}
	if c.DepartedMonths < 0 || c.HalfLifeDays < 0 || c.Depth < 0 || c.MinFiles < 0 || c.MaxCommitFiles < 0 {
		return errors.New("config values must not be negative")
	}
	for _, cr := range c.Critical {
		if strings.TrimSpace(cr.Path) == "" {
			return errors.New("critical entries need a path")
		}
	}
	return nil
}
