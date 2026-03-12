package main

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	PageID    string           `yaml:"page_id"`
	Direction string           `yaml:"direction"`
	Conflict  string           `yaml:"conflict"`
	Interval  int              `yaml:"interval"`
	TrashDays int              `yaml:"trash_days"`
	Recursive bool             `yaml:"recursive"`
	Index     *bool            `yaml:"index"`
	Children  map[string]Child `yaml:"children"`
	Exclude   []string         `yaml:"exclude"`
}

func (c Config) IndexEnabled() bool {
	if c.Index == nil {
		return true
	}
	return *c.Index
}

type Child struct {
	Title     string `yaml:"title"`
	Direction string `yaml:"direction"`
}

type GlobalConfig struct {
	Token string `yaml:"token"`
}

func DefaultConfig() Config {
	return Config{
		Direction: "both",
		Conflict:  "newer_wins",
		Interval:  300,
		TrashDays: 30,
		Exclude:   []string{".notion", ".DS_Store", "*.tmp", "_attachments", "INDEX.md"},
	}
}

func LoadConfig(notionDir string) (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(filepath.Join(notionDir, "config.yaml"))
	if err != nil {
		return cfg, fmt.Errorf("reading config.yaml: %w", err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parsing config.yaml: %w", err)
	}
	if cfg.PageID == "" {
		return cfg, fmt.Errorf("config.yaml: page_id is required")
	}
	return cfg, nil
}

func LoadToken() (string, error) {
	if t := os.Getenv("NOTION_TOKEN"); t != "" {
		return t, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(home, ".config", "notion-sync", "config.yaml"))
	if err != nil {
		return "", fmt.Errorf("no NOTION_TOKEN env var and no ~/.config/notion-sync/config.yaml found")
	}
	var gc GlobalConfig
	if err := yaml.Unmarshal(data, &gc); err != nil {
		return "", fmt.Errorf("parsing global config: %w", err)
	}
	if gc.Token == "" {
		return "", fmt.Errorf("token is empty in global config")
	}
	return gc.Token, nil
}

func (c Config) IsExcluded(name string) bool {
	for _, pat := range c.Exclude {
		if matched, _ := filepath.Match(pat, name); matched {
			return true
		}
		if name == pat {
			return true
		}
	}
	return false
}

func (c Config) DirectionFor(subdir string) string {
	if ch, ok := c.Children[subdir]; ok && ch.Direction != "" {
		return ch.Direction
	}
	return c.Direction
}

// FindNotionDir walks up from dir looking for a .notion/ directory.
// Returns the .notion dir path and the sync root (its parent).
func FindNotionDir(dir string) (notionDir, syncRoot string, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	for {
		candidate := filepath.Join(abs, ".notion")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", "", fmt.Errorf("no .notion directory found (searched up from %s)", dir)
		}
		abs = parent
	}
}
