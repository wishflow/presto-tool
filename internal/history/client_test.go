package history

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientFetchGzipAndCompactJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ui/api/query/q-1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Accept") != "application/json" || r.Header.Get("Accept-Encoding") != "gzip" {
			t.Errorf("unexpected request headers: %#v", r.Header)
		}
		w.Header().Set("Content-Encoding", "gzip")
		writer := gzip.NewWriter(w)
		_, _ = io.WriteString(writer, "{\n  \"queryId\": \"q-1\"\n}")
		_ = writer.Close()
	}))
	defer server.Close()
	client, err := NewClient(server.URL, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Fetch(context.Background(), "q-1")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"queryId":"q-1"}` {
		t.Fatalf("body = %q", got)
	}
}

func TestClientRetriesOnlyBounded404(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			http.Error(w, "not ready", http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"queryId":"q-1"}`)
	}))
	defer server.Close()
	client, _ := NewClient(server.URL, time.Second)
	if _, err := client.Fetch(context.Background(), "q-1"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("404 retry attempts = %d, want 3 total calls", calls.Load())
	}
}

func TestClientDoesNotRetryOtherHTTPStatus(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer server.Close()
	client, _ := NewClient(server.URL, time.Second)
	_, err := client.Fetch(context.Background(), "q-1")
	var statusErr *HTTPError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusForbidden {
		t.Fatalf("error = %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("HTTP %d attempts = %d, want 1", statusErr.StatusCode, calls.Load())
	}
}

func TestClientTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = io.WriteString(w, `{"queryId":"q-1"}`)
	}))
	defer server.Close()
	client, _ := NewClient(server.URL, 10*time.Millisecond)
	_, err := client.Fetch(context.Background(), "q-1")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}
}

func TestExportPrivateAndCompact(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "exports")
	path, size, err := Export(dir, "q-1", "raw", []byte(`{"queryId":"q-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(`{"queryId":"q-1"}`)) {
		t.Fatalf("size = %d", size)
	}
	if got, _ := os.Stat(dir); got.Mode().Perm() != 0o700 {
		t.Fatalf("directory mode = %o, want 700", got.Mode().Perm())
	}
	file, _ := os.Stat(path)
	if file.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %o, want 600", file.Mode().Perm())
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != `{"queryId":"q-1"}` {
		t.Fatalf("export contents = %q, err=%v", contents, err)
	}
}
