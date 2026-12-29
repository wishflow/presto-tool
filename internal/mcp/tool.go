package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"example.com/presto-tool/internal/config"
	"example.com/presto-tool/internal/history"
)

const ToolName = "presto_history_query"

// Tool fetches one query and returns only the requested normalized sections.
type Tool struct {
	Config config.Config
	Server string
}

type queryArgs struct {
	QueryRef      string   `json:"query_ref"`
	Sections      []string `json:"sections,omitempty"`
	StagePage     int      `json:"stage_page,omitempty"`
	StagePageSize int      `json:"stage_page_size,omitempty"`
	TaskPage      int      `json:"task_page,omitempty"`
	TaskPageSize  int      `json:"task_page_size,omitempty"`
}

type queryResult struct {
	QueryID       string         `json:"query_id"`
	QueryRef      string         `json:"query_ref"`
	Sections      map[string]any `json:"sections"`
	Warnings      []string       `json:"warnings"`
	RawExportPath string         `json:"raw_export_path"`
}

func (t *Tool) Call(ctx context.Context, raw json.RawMessage) (queryResult, error) {
	var args queryArgs
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return queryResult{}, fmt.Errorf("invalid tool arguments: %w", err)
	}
	if strings.TrimSpace(args.QueryRef) == "" {
		return queryResult{}, fmt.Errorf("query_ref is required")
	}
	if args.StagePage == 0 {
		args.StagePage = 1
	}
	if args.StagePageSize == 0 {
		args.StagePageSize = 50
	}
	if args.TaskPage == 0 {
		args.TaskPage = 1
	}
	if args.TaskPageSize == 0 {
		args.TaskPageSize = 100
	}
	ref, err := history.ParseQueryRef(args.QueryRef)
	if err != nil {
		return queryResult{}, err
	}
	baseURL := t.Server
	if baseURL == "" {
		baseURL = ref.ServerURL
	}
	if baseURL == "" {
		baseURL = t.Config.ServerURL
	}
	client, err := history.NewClient(baseURL, t.Config.Timeout)
	if err != nil {
		return queryResult{}, err
	}
	rawQuery, err := client.Fetch(ctx, ref.ID)
	if err != nil {
		return queryResult{}, err
	}
	dto, err := history.Normalize(rawQuery, ref.ID)
	if err != nil {
		return queryResult{}, err
	}
	selected, err := dto.Select(args.Sections, args.StagePage, args.StagePageSize, args.TaskPage, args.TaskPageSize)
	if err != nil {
		return queryResult{}, err
	}
	exportPath, _, err := history.Export(t.Config.ExportDir, ref.ID, "raw", rawQuery)
	if err != nil {
		return queryResult{}, err
	}
	return queryResult{QueryID: selected.QueryID, QueryRef: selected.QueryRef, Sections: selected.Sections, Warnings: selected.Warnings, RawExportPath: exportPath}, nil
}

func Spec() map[string]any {
	return map[string]any{
		"name":        ToolName,
		"description": "Fetch one Presto History Server query by canonical query ID or query.html URL. Returns requested normalized sections and the private raw JSON export path.",
		"inputSchema": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"query_ref": map[string]any{"type": "string", "description": "Canonical query ID or a query.html link."},
				"sections": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string", "enum": []string{"summary", "plan", "stages", "splits", "tasks"}},
					"description": "Sections to return; defaults to summary.",
				},
				"stage_page":      map[string]any{"type": "integer", "minimum": 1, "description": "Page for stages and split distributions; defaults to 1."},
				"stage_page_size": map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Stage page size; defaults to 50."},
				"task_page":       map[string]any{"type": "integer", "minimum": 1, "description": "Task timeline page; defaults to 1."},
				"task_page_size":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Task page size; defaults to 100."},
			},
			"required": []string{"query_ref"},
		},
	}
}
