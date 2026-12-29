package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/presto-tool/internal/config"
)

func TestMCPInitializeListAndCall(t *testing.T) {
	var requests int
	history := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/ui/api/query/q-mcp" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"queryId":"q-mcp","state":"RUNNING","queryStats":{},"outputStage":null}`)
	}))
	defer history.Close()
	configDir := t.TempDir()
	store := config.Store{Home: configDir}
	if _, err := store.Set("server_url", history.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set("export_dir", filepath.Join(configDir, "exports")); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"presto_history_query","arguments":{"query_ref":"q-mcp","sections":["summary"]}}}`,
	}, "\n")
	var output bytes.Buffer
	server := &Server{In: strings.NewReader(input), Out: &output, Tool: &Tool{Config: cfg}}
	if err := server.Serve(context.Background()); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("History Server calls = %d, want one", requests)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("responses = %d, output=%s", len(lines), output.String())
	}
	if !strings.Contains(lines[1], ToolName) {
		t.Fatalf("tools/list omitted tool: %s", lines[1])
	}
	var response map[string]any
	if err := json.Unmarshal([]byte(lines[2]), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	content := result["content"].([]any)[0].(map[string]any)
	text := content["text"].(string)
	if !strings.Contains(text, `"sections":{"summary"`) || !strings.Contains(text, "raw_export_path") || !strings.Contains(text, "missing_output_stage") {
		t.Fatalf("tool result text lacks export/warning: %s", text)
	}
	var toolResult struct {
		RawExportPath string `json:"raw_export_path"`
	}
	if err := json.Unmarshal([]byte(text), &toolResult); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(toolResult.RawExportPath); err != nil {
		t.Fatalf("raw export path missing: %v", err)
	}
}
