package history

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxResponseBytes = 256 << 20

// Client performs a compact, read-only History Server fetch per query and only
// retries a small bounded number of HTTP 404 responses.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient validates and normalizes the configured History Server URL.
func NewClient(baseURL string, timeout time.Duration) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("History Server URL is not configured; use --server or config set server_url")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("History Server URL must be an absolute http(s) URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("History Server URL must not contain credentials, query, or fragment")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{BaseURL: baseURL, HTTP: &http.Client{Timeout: timeout}}, nil
}

// Fetch returns the source response compacted to a single JSON document.
func (c *Client) Fetch(ctx context.Context, queryID string) ([]byte, error) {
	if _, err := validateQueryID(queryID); err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		body, err := c.fetchOnce(ctx, queryID)
		if err == nil {
			return body, nil
		}
		lastErr = err
		var statusErr *HTTPError
		if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusNotFound || attempt == 2 {
			return nil, err
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}

func (c *Client) fetchOnce(ctx context.Context, queryID string) ([]byte, error) {
	base, err := url.Parse(strings.TrimRight(c.BaseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("invalid History Server URL: %w", err)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/ui/api/query/" + queryID
	base.RawPath = ""
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create History Server request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Accept-Encoding", "gzip")
	request.Header.Set("User-Agent", "presto-tool")

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	response, err := httpClient.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("History Server request timed out: %w", err)
		}
		return nil, fmt.Errorf("History Server request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		message := strings.TrimSpace(string(body))
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return nil, &HTTPError{StatusCode: response.StatusCode, Message: message}
	}
	var reader io.Reader = response.Body
	if strings.EqualFold(strings.TrimSpace(response.Header.Get("Content-Encoding")), "gzip") {
		compressed, err := gzip.NewReader(response.Body)
		if err != nil {
			return nil, fmt.Errorf("decode gzip response: %w", err)
		}
		defer compressed.Close()
		reader = compressed
	}
	body, err := io.ReadAll(io.LimitReader(reader, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read History Server response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("History Server response exceeded %d byte limit", maxResponseBytes)
	}
	compact, err := compactJSON(body)
	if err != nil {
		return nil, fmt.Errorf("History Server returned invalid JSON: %w", err)
	}
	return compact, nil
}

type HTTPError struct {
	StatusCode int
	Message    string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("History Server returned HTTP %d: %s", e.StatusCode, e.Message)
}

func compactJSON(data []byte) ([]byte, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		return nil, err
	}
	return compact.Bytes(), nil
}
