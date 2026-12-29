package history

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var queryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,255}$`)

// QueryRef is a canonical query ID and an optional server URL inferred from a
// query.html link. Canonical IDs intentionally do not carry a server.
type QueryRef struct {
	ID        string
	ServerURL string
}

func ParseQueryRef(raw string) (QueryRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return QueryRef{}, errors.New("query_ref cannot be empty")
	}
	if strings.HasPrefix(strings.ToLower(raw), "http://") || strings.HasPrefix(strings.ToLower(raw), "https://") {
		return parseLink(raw)
	}
	if strings.ContainsAny(raw, "/?#") {
		return QueryRef{}, fmt.Errorf("query_ref must be a canonical query ID or a query.html link")
	}
	if !queryIDPattern.MatchString(raw) {
		return QueryRef{}, fmt.Errorf("invalid query ID %q", raw)
	}
	return QueryRef{ID: raw}, nil
}

func parseLink(raw string) (QueryRef, error) {
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return QueryRef{}, errors.New("query link must be an absolute http(s) URL")
	}
	if !strings.EqualFold(path.Base(strings.TrimSuffix(u.Path, "/")), "query.html") {
		return QueryRef{}, errors.New("URL does not point to query.html")
	}
	id, err := queryIDFromValues(u.RawQuery)
	if err != nil {
		return QueryRef{}, err
	}
	basePath := path.Dir(u.Path)
	if strings.HasSuffix(basePath, "/ui") {
		basePath = strings.TrimSuffix(basePath, "/ui")
	}
	if basePath == "." || basePath == "/" {
		basePath = ""
	}
	serverURL := u.Scheme + "://" + u.Host + strings.TrimRight(basePath, "/")
	return QueryRef{ID: id, ServerURL: serverURL}, nil
}

func queryIDFromValues(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("query.html link has no query ID")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "", fmt.Errorf("parse query.html link: %w", err)
	}
	for _, key := range []string{"queryId", "query_id", "id", "query", "q"} {
		if candidates := values[key]; len(candidates) > 0 && candidates[0] != "" {
			return validateQueryID(candidates[0])
		}
	}
	if len(values) != 1 {
		return "", errors.New("query.html link has no recognized query ID parameter")
	}
	for key, candidates := range values {
		if candidates == nil {
			continue
		}
		if candidates[0] != "" {
			return validateQueryID(candidates[0])
		}
		// Presto UI links commonly use query.html?<query-id>.
		return validateQueryID(key)
	}
	return "", errors.New("query.html link has no query ID")
}

func validateQueryID(id string) (string, error) {
	if !queryIDPattern.MatchString(id) {
		return "", fmt.Errorf("invalid query ID %q", id)
	}
	return id, nil
}
