package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreSetAndLoadPreservesOtherConfigLines(t *testing.T) {
	home := t.TempDir()
	store := Store{Home: home}
	path, err := store.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# keep this\nother_key = \"keep\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set("server_url", "https://history.example/"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set("export_dir", filepath.Join(home, "exports")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set("timeout", "2m"); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServerURL != "https://history.example" || cfg.ExportDir != filepath.Join(home, "exports") || cfg.Timeout != 2*time.Minute {
		t.Fatalf("unexpected config: %#v", cfg)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# keep this") || !strings.Contains(string(data), `other_key = "keep"`) {
		t.Fatalf("unrelated lines were not preserved: %s", data)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}
}

func TestValidateServerURL(t *testing.T) {
	for _, value := range []string{"https://history.example", "http://127.0.0.1:8080/presto"} {
		if err := ValidateServerURL(value); err != nil {
			t.Errorf("%q rejected: %v", value, err)
		}
	}
	for _, value := range []string{"history.example", "ftp://history.example", "https://user:user@example.invalid", "https://history.example?x=1"} {
		if err := ValidateServerURL(value); err == nil {
			t.Errorf("%q should be rejected", value)
		}
	}
}

func TestLoadRejectsRelativeExportDirectory(t *testing.T) {
	home := t.TempDir()
	store := Store{Home: home}
	path, _ := store.Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("export_dir = \"exports\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("relative export_dir error = %v", err)
	}
}
