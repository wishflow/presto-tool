package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testExecutable(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "presto-tool")
	if err := os.WriteFile(path, []byte("test binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallPiMCPIsIdempotentAndPreservesConfig(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, ".pi", "agent", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	initial := `{"otherSetting":{"enabled":true},"mcpServers":{"other":{"command":"other-tool","args":[]}}}`
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	options := Options{Home: home, Mode: ModeMCP, Agent: AgentPi, Executable: func() (string, error) { return testExecutable(t), nil }}
	first, err := Install(options)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Changed || first.ConfigPath != configPath {
		t.Fatalf("unexpected report: %#v", first)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	servers := document["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatal("installer removed another MCP server")
	}
	if _, ok := servers[serverName]; !ok {
		t.Fatal("installer did not add presto-tool")
	}
	if _, ok := document["otherSetting"]; !ok {
		t.Fatal("installer removed an unrelated top-level setting")
	}
	second, err := Install(options)
	if err != nil {
		t.Fatal(err)
	}
	if second.Changed || len(second.Actions) != 1 || second.Actions[0] != "already installed; no files changed" {
		t.Fatalf("second install was not a no-op: %#v", second)
	}
}

func TestInstallCodexMergesOnlyTargetTOMLSection(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("model = \"keep\"\n\n[mcp_servers.other]\ncommand = \"other-tool\"\nargs = []\n\n[mcp_servers.\"presto-tool\"] # keep table identity\ncommand = \"stale\"\nargs = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	options := Options{Home: home, Mode: ModeMCP, Agent: AgentCodex, Executable: func() (string, error) { return testExecutable(t), nil }}
	if _, err := Install(options); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `model = "keep"`) || !strings.Contains(text, "[mcp_servers.other]") || !strings.Contains(text, "[mcp_servers.presto-tool]") {
		t.Fatalf("config merge lost or failed to add a section:\n%s", text)
	}
	if strings.Count(text, "[mcp_servers.presto-tool]") != 1 {
		t.Fatalf("config merge duplicated the existing quoted section:\n%s", text)
	}
	second, err := Install(options)
	if err != nil || second.Changed {
		t.Fatalf("repeated Codex install changed config, report=%#v err=%v", second, err)
	}
}

func TestInstallOpenCodeMergesMCPAndPreservesJSONC(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	initial := "{\n  // keep this comment\n  \"model\": \"keep\",\n  \"mcp\": {\n    \"servers\": {\n      \"other\": {\"type\": \"local\", \"command\": [\"other-tool\"]},\n    },\n  },\n}\n"
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	options := Options{Home: home, Mode: ModeMCP, Agent: AgentOpenCode, Executable: func() (string, error) { return testExecutable(t), nil }}
	first, err := Install(options)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Changed || first.ConfigPath != configPath {
		t.Fatalf("unexpected report: %#v", first)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "// keep this comment") || !strings.Contains(string(data), `"model": "keep"`) {
		t.Fatal("OpenCode config merge lost unrelated JSONC content")
	}
	document, err := parseJSONC(data)
	if err != nil {
		t.Fatal(err)
	}
	server, err := jsoncObjectAtPath(document, []string{"mcp", "servers", serverName})
	if err != nil || server == nil {
		t.Fatalf("OpenCode MCP server was not added: err=%v", err)
	}
	serverValue := server.toAny().(map[string]any)
	if serverValue["type"] != "local" {
		t.Fatalf("unexpected MCP server type: %#v", serverValue["type"])
	}
	command, ok := serverValue["command"].([]any)
	if !ok || len(command) != 2 || command[1] != "mcp" {
		t.Fatalf("unexpected MCP command: %#v", serverValue["command"])
	}
	servers, err := jsoncObjectAtPath(document, []string{"mcp", "servers"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := servers.findMember("other"); err != nil || !ok {
		t.Fatal("OpenCode config merge removed another MCP server")
	}
	second, err := Install(options)
	if err != nil || second.Changed {
		t.Fatalf("repeated OpenCode install changed config, report=%#v err=%v", second, err)
	}
}

func TestInstallOpenCodeUsesJSONConfigWhenPresent(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(`{"model":"keep"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	options := Options{Home: home, Mode: ModeMCP, Agent: AgentOpenCode, Executable: func() (string, error) { return testExecutable(t), nil }}
	report, err := Install(options)
	if err != nil {
		t.Fatal(err)
	}
	if report.ConfigPath != configPath {
		t.Fatalf("installer selected an unexpected config path: %s", report.ConfigPath)
	}
}

func TestInstallOpenCodeCLIUsesGlobalSkillPath(t *testing.T) {
	home := t.TempDir()
	options := Options{Home: home, Mode: ModeCLI, Agent: AgentOpenCode, Executable: func() (string, error) { return testExecutable(t), nil }}
	report, err := Install(options)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".config", "opencode", "skills", "presto-tool", "SKILL.md")
	if report.SkillPath != want || report.ConfigPath != "" {
		t.Fatalf("unexpected OpenCode CLI install report: %#v", report)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("OpenCode CLI skill was not installed: %v", err)
	}
}

func TestInstallOpenCodeUpdatesOwnedFieldsAndPreservesOtherServerSettings(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	initial := `{"mcp":{"servers":{"presto-tool":{"type":"remote","command":["stale"],"environment":{"KEEP":"yes"},"disabled":true}}}}`
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	options := Options{Home: home, Mode: ModeMCP, Agent: AgentOpenCode, Executable: func() (string, error) { return testExecutable(t), nil }}
	if _, err := Install(options); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	document, err := parseJSONC(data)
	if err != nil {
		t.Fatal(err)
	}
	server, err := jsoncObjectAtPath(document, []string{"mcp", "servers", serverName})
	if err != nil {
		t.Fatal(err)
	}
	value := server.toAny().(map[string]any)
	if value["type"] != "local" || value["disabled"] != true {
		t.Fatalf("installer changed an unrelated MCP setting: %#v", value)
	}
	environment, ok := value["environment"].(map[string]any)
	if !ok || environment["KEEP"] != "yes" {
		t.Fatalf("installer removed an existing server setting: %#v", value["environment"])
	}
}

func TestInstallDryRunDoesNotWrite(t *testing.T) {
	home := t.TempDir()
	options := Options{Home: home, Mode: ModeCLI, Agent: AgentPi, DryRun: true, Executable: func() (string, error) { return testExecutable(t), nil }}
	report, err := Install(options)
	if err != nil {
		t.Fatal(err)
	}
	if report.Changed || len(report.Actions) != 2 {
		t.Fatalf("unexpected dry-run report: %#v", report)
	}
	if _, err := os.Stat(report.BinaryPath); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote binary: %v", err)
	}
}
