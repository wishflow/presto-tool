package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultTimeout = 30 * time.Second
	configDirName  = ".config/presto-tool"
	configFileName = "config.toml"
)

// Config is the local, non-secret configuration for the History Server client.
type Config struct {
	ServerURL string
	ExportDir string
	Timeout   time.Duration
}

// Store reads and updates ~/.config/presto-tool/config.toml.
type Store struct {
	Home string
}

func (s Store) Path() (string, error) {
	home := s.Home
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate home directory: %w", err)
		}
	}
	return filepath.Join(home, configDirName, configFileName), nil
}

func (s Store) Defaults() (Config, error) {
	home := s.Home
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return Config{}, fmt.Errorf("locate home directory: %w", err)
		}
	}
	return Config{
		ExportDir: filepath.Join(home, ".local", "share", "presto-tool", "exports"),
		Timeout:   defaultTimeout,
	}, nil
}

func (s Store) Load() (Config, error) {
	cfg, err := s.Defaults()
	if err != nil {
		return Config{}, err
	}
	path, err := s.Path()
	if err != nil {
		return Config{}, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("open config: %w", err)
	}
	defer file.Close()

	values, err := readValues(file)
	if err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if value, ok := values["server_url"]; ok {
		cfg.ServerURL = value
	}
	if value, ok := values["export_dir"]; ok {
		cfg.ExportDir = expandHome(value, s.Home)
	}
	if !filepath.IsAbs(cfg.ExportDir) {
		return Config{}, fmt.Errorf("config export_dir must be an absolute path: %q", cfg.ExportDir)
	}
	if value, ok := values["timeout"]; ok {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return Config{}, fmt.Errorf("config timeout must be a positive duration: %q", value)
		}
		cfg.Timeout = duration
	}
	if cfg.ServerURL != "" {
		if err := ValidateServerURL(cfg.ServerURL); err != nil {
			return Config{}, fmt.Errorf("config server_url: %w", err)
		}
	}
	return cfg, nil
}

func (s Store) Set(key, value string) (Config, error) {
	cfg, err := s.Load()
	if err != nil {
		return Config{}, err
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	switch key {
	case "server_url":
		if err := ValidateServerURL(value); err != nil {
			return Config{}, err
		}
		cfg.ServerURL = strings.TrimRight(value, "/")
	case "export_dir":
		if value == "" {
			return Config{}, errors.New("export_dir cannot be empty")
		}
		value = expandHome(value, s.Home)
		if !filepath.IsAbs(value) {
			return Config{}, errors.New("export_dir must be an absolute path")
		}
		cfg.ExportDir = filepath.Clean(value)
	case "timeout":
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return Config{}, errors.New("timeout must be a positive duration such as 30s or 2m")
		}
		cfg.Timeout = duration
	default:
		return Config{}, fmt.Errorf("unknown config key %q (use server_url, export_dir, or timeout)", key)
	}

	path, err := s.Path()
	if err != nil {
		return Config{}, err
	}
	text, err := readText(path)
	if err != nil {
		return Config{}, err
	}
	var serialized string
	switch key {
	case "server_url":
		serialized = strconv.Quote(cfg.ServerURL)
	case "export_dir":
		serialized = strconv.Quote(cfg.ExportDir)
	case "timeout":
		serialized = strconv.Quote(cfg.Timeout.String())
	}
	next, changed := setTopLevelKey(text, key, serialized)
	if !changed {
		return cfg, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Config{}, fmt.Errorf("create config directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(next), 0o600); err != nil {
		return Config{}, fmt.Errorf("write config: %w", err)
	}
	return cfg, nil
}

func ValidateServerURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("server_url must be an absolute http(s) URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("server_url must not contain credentials, query, or fragment")
	}
	return nil
}

func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read config: %w", err)
	}
	return string(data), nil
}

func readValues(file *os.File) (map[string]string, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 4096), 1<<20)
	lineNo := 0
	inTopLevel := true
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(stripTOMLComment(scanner.Text()))
		if strings.HasPrefix(line, "[") {
			inTopLevel = false
			continue
		}
		if line == "" || !inTopLevel {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("line %d: expected key = value", lineNo)
		}
		key := strings.TrimSpace(parts[0])
		if key != "server_url" && key != "export_dir" && key != "timeout" {
			continue
		}
		value, err := strconv.Unquote(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func setTopLevelKey(text, key, value string) (string, bool) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}
	inTop := true
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inTop = false
		}
		if !inTop {
			continue
		}
		parts := strings.SplitN(stripTOMLComment(line), "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) != key {
			continue
		}
		want := key + " = " + value
		if line == want {
			return text, false
		}
		lines[i] = want
		return strings.Join(lines, "\n") + "\n", true
	}
	lines = append(lines, key+" = "+value)
	return strings.Join(lines, "\n") + "\n", true
}

func stripTOMLComment(line string) string {
	quoted, escaped := false, false
	for index, char := range line {
		if escaped {
			escaped = false
			continue
		}
		if quoted && char == '\\' {
			escaped = true
			continue
		}
		if char == '"' {
			quoted = !quoted
			continue
		}
		if char == '#' && !quoted {
			return line[:index]
		}
	}
	return line
}

func expandHome(path, configuredHome string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home := configuredHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), string(filepath.Separator)))
}
