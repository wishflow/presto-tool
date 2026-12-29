package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var safeFilename = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// Export writes a private, compact JSON file and returns its path and byte size.
func Export(dir, queryID, kind string, value []byte) (string, int64, error) {
	if dir == "" {
		return "", 0, fmt.Errorf("export directory is empty")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, fmt.Errorf("create export directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", 0, fmt.Errorf("secure export directory: %w", err)
	}
	queryID = safeFilename.ReplaceAllString(queryID, "_")
	if queryID == "" {
		queryID = "query"
	}
	kind = safeFilename.ReplaceAllString(kind, "_")
	if kind == "" {
		kind = "raw"
	}
	filename := fmt.Sprintf("%s_%s_%s.json", queryID, kind, time.Now().UTC().Format("20060102T150405.000000000Z"))
	path := filepath.Join(dir, filename)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", 0, fmt.Errorf("create export file: %w", err)
	}
	if _, err := file.Write(value); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", 0, fmt.Errorf("write export file: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", 0, fmt.Errorf("sync export file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", 0, fmt.Errorf("close export file: %w", err)
	}
	return path, int64(len(value)), nil
}

// MarshalCompact uses JSON's deterministic struct/map key encoding and no
// indentation, matching the compact raw-export format.
func MarshalCompact(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return []byte(strings.TrimSpace(string(encoded))), nil
}
