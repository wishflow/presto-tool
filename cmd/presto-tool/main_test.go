package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/presto-tool/internal/config"
)

func TestRunQueryExportsFullRawAndPrintsManifest(t *testing.T) {
	const body = "{\n  \"queryId\": \"q-1\", \"state\": \"FINISHED\", \"queryStats\": {}, \"outputStage\": null\n}"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	home := t.TempDir()
	store := config.Store{Home: home}
	if _, err := store.Set("server_url", server.URL); err != nil {
		t.Fatal(err)
	}
	var stdout strings.Builder
	if err := runQuery(t.Context(), store, "q-1", "query", "", 0, false, 1, 50, &stdout); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		QueryID    string   `json:"query_id"`
		State      *string  `json:"state"`
		Kind       string   `json:"kind"`
		ExportPath string   `json:"export_path"`
		Bytes      int      `json:"bytes"`
		Warnings   []string `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout.String()), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.QueryID != "q-1" || manifest.State == nil || *manifest.State != "FINISHED" || manifest.Kind != "raw" || manifest.ExportPath == "" {
		t.Fatalf("unexpected manifest: %#v", manifest)
	}
	contents, err := os.ReadFile(manifest.ExportPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contents), "\n") || string(contents) != `{"queryId":"q-1","state":"FINISHED","queryStats":{},"outputStage":null}` {
		t.Fatalf("raw export was not compact: %s", contents)
	}
	if manifest.Bytes != len(contents) || !strings.Contains(strings.Join(manifest.Warnings, ","), "missing_output_stage") {
		t.Fatalf("manifest bytes/warnings are wrong: %#v", manifest)
	}
}

func TestRunQueryStdoutRequiresExplicitRequestAndReturnsDTO(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"queryId":"q-2","state":"RUNNING","queryStats":{},"outputStage":{"stageId":"0","state":"RUNNING","plan":{"id":"output"},"tasks":[]}}`))
	}))
	defer server.Close()
	home := t.TempDir()
	store := config.Store{Home: home}
	if _, err := store.Set("server_url", server.URL); err != nil {
		t.Fatal(err)
	}
	var stdout strings.Builder
	if err := runQuery(t.Context(), store, "q-2", "plan", "", 0, true, 1, 50, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"sections":{"plan":{"id":"output"}}`) || strings.Contains(stdout.String(), "export_path") {
		t.Fatalf("stdout did not contain selected DTO: %s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "share", "presto-tool", "exports")); !os.IsNotExist(err) {
		t.Fatalf("stdout mode wrote an export: %v", err)
	}
}

func TestRunQueryExportsSelectedDTO(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"queryId":"q-plan","state":"FINISHED","queryStats":{},"outputStage":{"stageId":"0","state":"FINISHED","plan":{"root":{"id":"output"}},"tasks":[]}}`))
	}))
	defer server.Close()
	home := t.TempDir()
	store := config.Store{Home: home}
	if _, err := store.Set("server_url", server.URL); err != nil {
		t.Fatal(err)
	}
	var stdout strings.Builder
	if err := runQuery(t.Context(), store, "q-plan", "plan", "", 0, false, 1, 50, &stdout); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Kind       string `json:"kind"`
		ExportPath string `json:"export_path"`
	}
	if err := json.Unmarshal([]byte(stdout.String()), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Kind != "plan" || manifest.ExportPath == "" {
		t.Fatalf("unexpected selected DTO manifest: %#v", manifest)
	}
	contents, err := os.ReadFile(manifest.ExportPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), `"sections":{"plan":{"root":{"id":"output"}}}`) || strings.Contains(string(contents), `"query":"`) {
		t.Fatalf("selected export is not the corresponding DTO: %s", contents)
	}
}

func TestNewRootCommandSupportsOneCallServerOverride(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"queryId":"q-3","state":"FINISHED","queryStats":{},"outputStage":null}`))
	}))
	defer server.Close()
	var stdout strings.Builder
	var stderr strings.Builder
	root := newRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"query", "q-3", "--server", server.URL})
	root.SetContext(t.Context())
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"query_id":"q-3"`) {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
	if strings.Contains(stderr.String(), "error") {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
}
