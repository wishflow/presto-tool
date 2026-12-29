package installer

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed assets/*.md
var skillAssets embed.FS

const (
	ModeCLI = "cli"
	ModeMCP = "mcp"

	AgentPi       = "pi"
	AgentCodex    = "codex"
	AgentOpenCode = "opencode"

	binaryName = "presto-tool"
	serverName = "presto-tool"
)

type Options struct {
	Home       string
	Mode       string
	Agent      string
	DryRun     bool
	Executable func() (string, error)
}

type Report struct {
	Agent      string   `json:"agent"`
	Mode       string   `json:"mode"`
	BinaryPath string   `json:"binary_path"`
	SkillPath  string   `json:"skill_path"`
	ConfigPath string   `json:"config_path,omitempty"`
	DryRun     bool     `json:"dry_run"`
	Changed    bool     `json:"changed"`
	Actions    []string `json:"actions"`
}

func Install(opts Options) (Report, error) {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != ModeCLI && mode != ModeMCP {
		return Report{}, fmt.Errorf("install mode must be cli or mcp")
	}
	agent := strings.ToLower(strings.TrimSpace(opts.Agent))
	if agent != AgentPi && agent != AgentCodex && agent != AgentOpenCode {
		return Report{}, fmt.Errorf("install agent must be pi, codex, or opencode")
	}
	home := opts.Home
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return Report{}, fmt.Errorf("locate home directory: %w", err)
		}
	}
	binPath := filepath.Join(home, ".local", "bin", binaryName)
	skillName := binaryName
	assetName := "cli.md"
	if mode == ModeMCP {
		skillName += "-mcp"
		assetName = "mcp.md"
	}
	skillDir := ""
	if agent == AgentPi {
		skillDir = filepath.Join(home, ".pi", "agent", "skills", skillName)
	} else if agent == AgentCodex {
		skillDir = filepath.Join(home, ".codex", "skills", skillName)
	} else {
		skillDir = filepath.Join(home, ".config", "opencode", "skills", skillName)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	report := Report{Agent: agent, Mode: mode, BinaryPath: binPath, SkillPath: skillPath, DryRun: opts.DryRun}

	source, err := executable(opts)
	if err != nil {
		return report, err
	}
	if opts.DryRun {
		report.Actions = append(report.Actions, "copy binary to "+binPath)
	} else {
		changed, err := installBinary(source, binPath)
		if err != nil {
			return report, err
		}
		report.Changed = report.Changed || changed
		if changed {
			report.Actions = append(report.Actions, "copied binary to "+binPath)
		}
	}

	asset, err := skillAssets.ReadFile(filepath.ToSlash(filepath.Join("assets", assetName)))
	if err != nil {
		return report, fmt.Errorf("read embedded skill: %w", err)
	}
	if opts.DryRun {
		report.Actions = append(report.Actions, "write skill to "+skillPath)
	} else {
		changed, err := writeIfChanged(skillPath, asset, 0o644)
		if err != nil {
			return report, err
		}
		report.Changed = report.Changed || changed
		if changed {
			report.Actions = append(report.Actions, "wrote skill to "+skillPath)
		}
	}

	if mode == ModeMCP {
		configPath := mcpConfigPath(home, agent)
		report.ConfigPath = configPath
		if opts.DryRun {
			report.Actions = append(report.Actions, "merge MCP server entry in "+configPath)
		} else {
			changed, err := mergeMCPConfig(configPath, agent, binPath)
			if err != nil {
				return report, err
			}
			report.Changed = report.Changed || changed
			if changed {
				report.Actions = append(report.Actions, "merged MCP server entry in "+configPath)
			}
		}
	}
	if len(report.Actions) == 0 {
		report.Actions = []string{"already installed; no files changed"}
	}
	return report, nil
}

func executable(opts Options) (string, error) {
	if opts.Executable != nil {
		path, err := opts.Executable()
		if err != nil {
			return "", fmt.Errorf("locate executable: %w", err)
		}
		return path, nil
	}
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	return path, nil
}

func installBinary(source, target string) (bool, error) {
	if filepath.Clean(source) == filepath.Clean(target) {
		return false, nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return false, fmt.Errorf("read current executable: %w", err)
	}
	return writeIfChanged(target, data, 0o755)
}

func writeIfChanged(path string, data []byte, mode fs.FileMode) (bool, error) {
	current, err := os.ReadFile(path)
	if err == nil && bytes.Equal(current, data) {
		return false, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, fmt.Errorf("create directory for %s: %w", path, err)
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, mode); err != nil {
		return false, fmt.Errorf("write %s: %w", temporary, err)
	}
	if err := os.Chmod(temporary, mode); err != nil {
		_ = os.Remove(temporary)
		return false, fmt.Errorf("set permissions on %s: %w", temporary, err)
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return false, fmt.Errorf("replace %s: %w", path, err)
	}
	return true, nil
}

func mcpConfigPath(home, agent string) string {
	if agent == AgentPi {
		return filepath.Join(home, ".pi", "agent", "mcp.json")
	}
	if agent == AgentOpenCode {
		return opencodeConfigPath(home)
	}
	return filepath.Join(home, ".codex", "config.toml")
}

func mergeMCPConfig(path, agent, binary string) (bool, error) {
	if agent == AgentPi {
		return mergePiConfig(path, binary)
	}
	if agent == AgentOpenCode {
		return mergeOpenCodeConfig(path, binary)
	}
	return mergeCodexConfig(path, binary)
}

func mergePiConfig(path, binary string) (bool, error) {
	document := map[string]any{}
	mode := fs.FileMode(0o600)
	data, err := os.ReadFile(path)
	if err == nil {
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
		if err := json.Unmarshal(data, &document); err != nil {
			return false, fmt.Errorf("parse Pi MCP config %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read Pi MCP config: %w", err)
	}
	servers := map[string]any{}
	if existing, ok := document["mcpServers"]; ok && existing != nil {
		typed, ok := existing.(map[string]any)
		if !ok {
			return false, fmt.Errorf("Pi MCP config %s has a non-object mcpServers; left unchanged", path)
		}
		servers = typed
	}
	wanted := map[string]any{"command": binary, "args": []any{"mcp"}}
	if current, ok := servers[serverName]; ok && sameJSON(current, wanted) {
		return false, nil
	}
	servers[serverName] = wanted
	document["mcpServers"] = servers
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return false, err
	}
	encoded = append(encoded, '\n')
	return writeIfChangedWithMode(path, encoded, mode)
}

func mergeCodexConfig(path, binary string) (bool, error) {
	data, err := os.ReadFile(path)
	mode := fs.FileMode(0o600)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read Codex config: %w", err)
	}
	if err == nil {
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
	}
	header := "[mcp_servers." + serverName + "]"
	body := header + "\ncommand = " + strconv.Quote(binary) + "\nargs = [\"mcp\"]\nstartup_timeout_sec = 30\n"
	text := string(data)
	next, changed := setTOMLSection(text, header, strings.TrimSuffix(body, "\n"))
	if !changed {
		return false, nil
	}
	return writeIfChangedWithMode(path, []byte(next), mode)
}

func writeIfChangedWithMode(path string, data []byte, mode fs.FileMode) (bool, error) {
	return writeIfChanged(path, data, mode)
}

func setTOMLSection(text, header, body string) (string, bool) {
	text = strings.TrimRight(text, "\n")
	lines := []string{}
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	wantedHeader := normalizedTOMLHeader(header)
	start, end := -1, len(lines)
	for i, line := range lines {
		currentHeader := normalizedTOMLHeader(line)
		if currentHeader == wantedHeader {
			start = i
			continue
		}
		if start >= 0 && currentHeader != "" && !strings.HasPrefix(currentHeader, wantedHeader+".") {
			end = i
			break
		}
	}
	wanted := strings.Split(body, "\n")
	if start >= 0 {
		if equalLines(lines[start:end], wanted) {
			return text + "\n", false
		}
		merged := append([]string(nil), lines[:start]...)
		merged = append(merged, wanted...)
		merged = append(merged, lines[end:]...)
		return strings.Join(merged, "\n") + "\n", true
	}
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
		lines = append(lines, "")
	}
	lines = append(lines, wanted...)
	return strings.Join(lines, "\n") + "\n", true
}

func normalizedTOMLHeader(line string) string {
	line = strings.TrimSpace(stripTOMLComment(line))
	if len(line) < 2 || line[0] != '[' || line[len(line)-1] != ']' {
		return ""
	}
	name := strings.TrimSpace(line[1 : len(line)-1])
	name = strings.ReplaceAll(name, `"`, "")
	name = strings.ReplaceAll(name, "'", "")
	return strings.TrimSpace(name)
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

func equalLines(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func sameJSON(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}
