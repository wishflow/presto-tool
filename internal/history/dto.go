package history

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

var sectionNames = []string{"summary", "plan", "stages", "splits", "tasks"}

// DTO is the normalized, agent-friendly view of one History Server response.
type DTO struct {
	QueryID  string
	QueryRef string
	Summary  Summary
	Plan     json.RawMessage
	Stages   []Stage
	Splits   []SplitDistribution
	Tasks    []TaskTimeline
	Warnings []string
}

type Summary struct {
	QueryID              string          `json:"query_id"`
	QueryRef             string          `json:"query_ref"`
	State                *string         `json:"state"`
	StateInfo            *string         `json:"state_info"`
	Query                *string         `json:"query"`
	QueryType            *string         `json:"query_type"`
	User                 *string         `json:"user"`
	Source               *string         `json:"source"`
	Catalog              *string         `json:"catalog"`
	Schema               *string         `json:"schema"`
	ResourceGroup        json.RawMessage `json:"resource_group"`
	CreatedAt            *string         `json:"created_at"`
	ExecutionStartedAt   *string         `json:"execution_started_at"`
	EndedAt              *string         `json:"ended_at"`
	ElapsedMS            *float64        `json:"elapsed_ms"`
	QueuedMS             *float64        `json:"queued_ms"`
	AnalysisMS           *float64        `json:"analysis_ms"`
	PlanningMS           *float64        `json:"planning_ms"`
	ExecutionMS          *float64        `json:"execution_ms"`
	CPUTimeMS            *float64        `json:"cpu_time_ms"`
	WallTimeMS           *float64        `json:"wall_time_ms"`
	ProcessedInputBytes  *int64          `json:"processed_input_bytes"`
	ProcessedInputRows   *int64          `json:"processed_input_rows"`
	OutputBytes          *int64          `json:"output_bytes"`
	OutputRows           *int64          `json:"output_rows"`
	OutputStagePresent   bool            `json:"output_stage_present"`
	UpdateType           *string         `json:"update_type"`
	UpdateCount          *int64          `json:"update_count"`
	OutputStageID        *string         `json:"output_stage_id"`
	OutputCatalog        *string         `json:"output_catalog"`
	OutputSchema         *string         `json:"output_schema"`
	OutputTable          *string         `json:"output_table"`
	FieldNames           *[]string       `json:"field_names"`
	ReferencedTableCount *int64          `json:"referenced_table_count"`
}

type Stage struct {
	StageID          *string  `json:"stage_id"`
	State            *string  `json:"state"`
	Done             *bool    `json:"done"`
	TaskCount        int      `json:"task_count"`
	TotalDrivers     *int64   `json:"total_drivers"`
	QueuedDrivers    *int64   `json:"queued_drivers"`
	RunningDrivers   *int64   `json:"running_drivers"`
	CompletedDrivers *int64   `json:"completed_drivers"`
	InputBytes       *int64   `json:"input_bytes"`
	InputRows        *int64   `json:"input_rows"`
	OutputBytes      *int64   `json:"output_bytes"`
	OutputRows       *int64   `json:"output_rows"`
	CPUTimeMS        *float64 `json:"cpu_time_ms"`
	WallTimeMS       *float64 `json:"wall_time_ms"`
}

// SplitDistribution retains History Server's per-stage split statistics. It
// never exposes individual split records.
type SplitDistribution struct {
	StageID           *string         `json:"stage_id"`
	TaskCount         int             `json:"task_count"`
	SplitDistribution json.RawMessage `json:"split_distribution"`
}

type TaskTimeline struct {
	StageID          *string  `json:"stage_id"`
	TaskID           *string  `json:"task_id"`
	State            *string  `json:"state"`
	NodeID           *string  `json:"node_id"`
	Host             *string  `json:"host"`
	CreatedAt        *string  `json:"created_at"`
	FirstStartAt     *string  `json:"first_start_at"`
	LastStartAt      *string  `json:"last_start_at"`
	LastEndAt        *string  `json:"last_end_at"`
	ElapsedMS        *float64 `json:"elapsed_ms"`
	CPUTimeMS        *float64 `json:"cpu_time_ms"`
	TotalDrivers     *int64   `json:"total_drivers"`
	QueuedDrivers    *int64   `json:"queued_drivers"`
	RunningDrivers   *int64   `json:"running_drivers"`
	CompletedDrivers *int64   `json:"completed_drivers"`
}

type Page[T any] struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
	Items    []T `json:"items"`
}

type SelectedDTO struct {
	QueryID  string         `json:"query_id"`
	QueryRef string         `json:"query_ref"`
	Sections map[string]any `json:"sections"`
	Warnings []string       `json:"warnings"`
}

// Normalize derives the DTO from one raw query response. All nullable source
// fields are emitted as JSON null instead of being replaced with zero values.
func Normalize(raw []byte, requestedID string) (*DTO, error) {
	var root map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("decode query response: %w", err)
	}
	if root == nil {
		return nil, fmt.Errorf("query response must be a JSON object")
	}

	returnedID := stringValue(root["queryId"])
	queryID := returnedID
	if queryID == "" {
		queryID = requestedID
	}
	warnings := make([]string, 0, 3)
	outputStage := root["outputStage"]
	outputStagePresent := len(outputStage) > 0 && !isNull(outputStage)
	if !outputStagePresent {
		warnings = append(warnings, "missing_output_stage")
	}
	if !hasNonNull(root["queryStats"]) && !hasNonNull(root["stats"]) {
		warnings = append(warnings, "missing_query_stats")
	}
	if outputStagePresent && !hasNonNull(field(object(outputStage), "plan")) && !hasNonNull(root["plan"]) {
		warnings = append(warnings, "missing_output_plan")
	}

	stats := object(root["queryStats"])
	if stats == nil {
		stats = object(root["stats"])
	}
	session := object(root["session"])
	stageRaw := object(outputStage)
	plan := field(stageRaw, "plan")
	if len(plan) == 0 {
		plan = field(root, "plan")
	}
	if len(plan) == 0 || isNull(plan) {
		plan = json.RawMessage("null")
	}

	stateInfo := stringValuePtr(root["stateInfo"])
	if stateInfo == nil {
		failureInfo := object(root["failureInfo"])
		stateInfo = stringValuePtr(failureInfo["message"])
	}
	resourceGroup := field(root, "resourceGroupId")
	if hasNonNull(session["resourceGroupId"]) {
		resourceGroup = session["resourceGroupId"]
	}
	if len(resourceGroup) == 0 {
		resourceGroup = json.RawMessage("null")
	}
	output := object(root["output"])
	var referencedTableCount *int64
	if len(root["referencedTables"]) > 0 && !isNull(root["referencedTables"]) {
		referencedTableCount = int64Ptr(int64(len(array(root["referencedTables"]))))
	}

	dto := &DTO{QueryID: queryID, QueryRef: requestedID, Plan: plan, Warnings: warnings}
	dto.Summary = Summary{
		QueryID:              queryID,
		QueryRef:             requestedID,
		State:                stringValuePtr(root["state"]),
		StateInfo:            stateInfo,
		Query:                stringValuePtr(root["query"]),
		QueryType:            stringValuePtr(root["queryType"]),
		User:                 stringValuePtr(session["user"]),
		Source:               stringValuePtr(session["source"]),
		Catalog:              stringValuePtr(session["catalog"]),
		Schema:               stringValuePtr(session["schema"]),
		ResourceGroup:        append(json.RawMessage(nil), resourceGroup...),
		CreatedAt:            stringValuePtr(stats["createTime"]),
		ExecutionStartedAt:   stringValuePtr(stats["executionStartTime"]),
		EndedAt:              stringValuePtr(stats["endTime"]),
		ElapsedMS:            durationMS(stats["elapsedTime"]),
		QueuedMS:             durationMS(stats["queuedTime"]),
		AnalysisMS:           durationMS(stats["analysisTime"]),
		PlanningMS:           firstDuration(stats, "totalPlanningTime", "planningTime"),
		ExecutionMS:          durationMS(stats["executionTime"]),
		CPUTimeMS:            durationMS(stats["totalCpuTime"]),
		WallTimeMS:           durationMS(stats["totalScheduledTime"]),
		ProcessedInputBytes:  sizeBytesPtr(stats["processedInputDataSize"]),
		ProcessedInputRows:   int64ValuePtr(stats["processedInputPositions"]),
		OutputBytes:          sizeBytesPtr(stats["outputDataSize"]),
		OutputRows:           int64ValuePtr(stats["outputPositions"]),
		OutputStagePresent:   outputStagePresent,
		UpdateType:           stringValuePtr(root["updateType"]),
		UpdateCount:          int64ValuePtr(root["updateCount"]),
		OutputStageID:        stringValuePtr(stageRaw["stageId"]),
		OutputCatalog:        stringValuePtr(output["catalogName"]),
		OutputSchema:         stringValuePtr(output["schema"]),
		OutputTable:          stringValuePtr(output["table"]),
		FieldNames:           stringArrayPtr(root["fieldNames"]),
		ReferencedTableCount: referencedTableCount,
	}

	dto.Stages, dto.Splits, dto.Tasks = normalizeStageTree(stageRaw)
	return dto, nil
}

func (d *DTO) Select(sections []string, stagePage, stagePageSize, taskPage, taskPageSize int) (SelectedDTO, error) {
	if len(sections) == 0 {
		sections = []string{"summary"}
	}
	if stagePage < 1 || taskPage < 1 {
		return SelectedDTO{}, fmt.Errorf("page numbers must be >= 1")
	}
	if stagePageSize < 1 || stagePageSize > 100 || taskPageSize < 1 || taskPageSize > 200 {
		return SelectedDTO{}, fmt.Errorf("stage_page_size must be 1..100 and task_page_size must be 1..200")
	}
	selected := SelectedDTO{QueryID: d.QueryID, QueryRef: d.QueryRef, Sections: make(map[string]any, len(sections)), Warnings: append([]string{}, d.Warnings...)}
	seen := map[string]bool{}
	for _, section := range sections {
		section = strings.ToLower(strings.TrimSpace(section))
		if seen[section] {
			continue
		}
		seen[section] = true
		switch section {
		case "summary":
			selected.Sections[section] = d.Summary
		case "plan":
			selected.Sections[section] = d.Plan
		case "stages":
			selected.Sections[section] = page(d.Stages, stagePage, stagePageSize)
		case "splits":
			selected.Sections[section] = page(d.Splits, stagePage, stagePageSize)
		case "tasks":
			selected.Sections[section] = page(d.Tasks, taskPage, taskPageSize)
		default:
			return SelectedDTO{}, fmt.Errorf("unknown section %q; use summary, plan, stages, splits, or tasks", section)
		}
	}
	return selected, nil
}

func (d *DTO) Section(name string, stagePage, stagePageSize, taskPage, taskPageSize int) (SelectedDTO, error) {
	return d.Select([]string{name}, stagePage, stagePageSize, taskPage, taskPageSize)
}

func page[T any](items []T, number, size int) Page[T] {
	start := (number - 1) * size
	if start > len(items) {
		start = len(items)
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return Page[T]{Page: number, PageSize: size, Total: len(items), Items: items[start:end]}
}

func normalizeStageTree(outputStage map[string]json.RawMessage) ([]Stage, []SplitDistribution, []TaskTimeline) {
	stages := make([]Stage, 0)
	distributions := make([]SplitDistribution, 0)
	tasks := make([]TaskTimeline, 0)
	var walk func(map[string]json.RawMessage)
	walk = func(stage map[string]json.RawMessage) {
		if stage == nil {
			return
		}
		stageID := stringValuePtr(stage["stageId"])
		stats := object(stage["stageStats"])
		if stats == nil {
			stats = object(stage["stats"])
		}
		taskValues := array(stage["tasks"])
		stages = append(stages, Stage{
			StageID:          stageID,
			State:            stringValuePtr(stage["state"]),
			Done:             boolValuePtr(stage["done"]),
			TaskCount:        len(taskValues),
			TotalDrivers:     int64ValuePtr(stats["totalDrivers"]),
			QueuedDrivers:    int64ValuePtr(stats["queuedDrivers"]),
			RunningDrivers:   int64ValuePtr(stats["runningDrivers"]),
			CompletedDrivers: int64ValuePtr(stats["completedDrivers"]),
			InputBytes:       sizeBytesPtr(stats["rawInputDataSize"]),
			InputRows:        int64ValuePtr(stats["rawInputPositions"]),
			OutputBytes:      sizeBytesPtr(stats["outputDataSize"]),
			OutputRows:       int64ValuePtr(stats["outputPositions"]),
			CPUTimeMS:        durationMS(stats["totalCpuTime"]),
			WallTimeMS:       durationMS(stats["totalScheduledTime"]),
		})

		distribution, stageTasks := normalizeTasks(stageID, stats, taskValues)
		distributions = append(distributions, distribution)
		tasks = append(tasks, stageTasks...)
		for _, subStage := range array(stage["subStages"]) {
			walk(object(subStage))
		}
	}
	walk(outputStage)
	sort.SliceStable(tasks, func(i, j int) bool {
		left, leftOK := parseTime(tasks[i].FirstStartAt)
		right, rightOK := parseTime(tasks[j].FirstStartAt)
		if !leftOK && !rightOK {
			return false
		}
		if !leftOK {
			return false
		}
		if !rightOK {
			return true
		}
		return left.Before(right)
	})
	return stages, distributions, tasks
}

func normalizeTasks(stageID *string, stageStats map[string]json.RawMessage, taskValues []json.RawMessage) (SplitDistribution, []TaskTimeline) {
	splitStats := field(stageStats, "getSplitDistribution")
	if len(splitStats) == 0 {
		splitStats = json.RawMessage("null")
	}
	distribution := SplitDistribution{StageID: stageID, TaskCount: len(taskValues), SplitDistribution: append(json.RawMessage(nil), splitStats...)}
	tasks := make([]TaskTimeline, 0, len(taskValues))
	for _, raw := range taskValues {
		task := object(raw)
		status := object(task["taskStatus"])
		stats := object(task["stats"])
		if stats == nil {
			stats = object(task["taskStats"])
		}
		tasks = append(tasks, TaskTimeline{
			StageID:          stageID,
			TaskID:           firstString(status, "taskId", "id"),
			State:            stringValuePtr(status["state"]),
			NodeID:           stringValuePtr(status["nodeId"]),
			Host:             stringValuePtr(task["host"]),
			CreatedAt:        stringValuePtr(stats["createTime"]),
			FirstStartAt:     stringValuePtr(stats["firstStartTime"]),
			LastStartAt:      stringValuePtr(stats["lastStartTime"]),
			LastEndAt:        stringValuePtr(stats["lastEndTime"]),
			ElapsedMS:        durationMS(stats["elapsedTime"]),
			CPUTimeMS:        durationMS(stats["totalCpuTime"]),
			TotalDrivers:     int64ValuePtr(stats["totalDrivers"]),
			QueuedDrivers:    int64ValuePtr(stats["queuedDrivers"]),
			RunningDrivers:   int64ValuePtr(stats["runningDrivers"]),
			CompletedDrivers: int64ValuePtr(stats["completedDrivers"]),
		})
	}
	return distribution, tasks
}

func object(raw json.RawMessage) map[string]json.RawMessage {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return value
}

func array(raw json.RawMessage) []json.RawMessage {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var value []json.RawMessage
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return value
}

func field(value map[string]json.RawMessage, key string) json.RawMessage {
	if value == nil {
		return nil
	}
	return value[key]
}

func hasNonNull(raw json.RawMessage) bool { return len(raw) > 0 && !isNull(raw) }

func isNull(raw json.RawMessage) bool { return strings.TrimSpace(string(raw)) == "null" }

func stringValue(raw json.RawMessage) string {
	var value string
	if len(raw) > 0 && json.Unmarshal(raw, &value) == nil {
		return value
	}
	return ""
}

func stringValuePtr(raw json.RawMessage) *string {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return &value
}

func firstString(value map[string]json.RawMessage, keys ...string) *string {
	for _, key := range keys {
		if raw, ok := value[key]; ok {
			return stringValuePtr(raw)
		}
	}
	return nil
}

func stringArrayPtr(raw json.RawMessage) *[]string {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var values []string
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	return &values
}

func boolValuePtr(raw json.RawMessage) *bool {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var value bool
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return &value
}

func int64ValuePtr(raw json.RawMessage) *int64 {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var value json.Number
	if json.Unmarshal(raw, &value) == nil {
		parsed, err := value.Int64()
		if err == nil {
			return &parsed
		}
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		parsed, err := parseInteger(text)
		if err == nil {
			return &parsed
		}
	}
	return nil
}

func sizeBytesPtr(raw json.RawMessage) *int64 {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var text string
	if len(raw) > 0 && raw[0] == '"' {
		if json.Unmarshal(raw, &text) != nil {
			return nil
		}
	} else {
		return int64ValuePtr(raw)
	}
	bytes, err := parseSize(text)
	if err != nil {
		return nil
	}
	return int64Ptr(bytes)
}

func parseSize(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("empty size")
	}
	cut := 0
	for cut < len(value) && (value[cut] == '.' || value[cut] == '-' || value[cut] == '+' || value[cut] >= '0' && value[cut] <= '9') {
		cut++
	}
	if cut == 0 {
		return 0, fmt.Errorf("invalid size %q", value)
	}
	amount, err := strconv.ParseFloat(value[:cut], 64)
	if err != nil {
		return 0, err
	}
	unit := strings.ToLower(strings.TrimSpace(value[cut:]))
	multipliers := map[string]float64{
		"": 1, "b": 1,
		"kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12, "pb": 1e15,
		"kib": 1 << 10, "mib": 1 << 20, "gib": 1 << 30, "tib": 1 << 40, "pib": 1 << 50,
	}
	multiplier, ok := multipliers[unit]
	if !ok {
		return 0, fmt.Errorf("unknown size unit %q", unit)
	}
	return int64(math.Round(amount * multiplier)), nil
}

func parseInteger(value string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
}

func durationMS(raw json.RawMessage) *float64 {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if duration, err := time.ParseDuration(text); err == nil {
			return float64Ptr(float64(duration) / float64(time.Millisecond))
		}
		if duration, err := parseClockDuration(text); err == nil {
			return float64Ptr(duration)
		}
		return nil
	}
	var number float64
	if json.Unmarshal(raw, &number) == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
		return float64Ptr(number)
	}
	return nil
}

func firstDuration(values map[string]json.RawMessage, keys ...string) *float64 {
	for _, key := range keys {
		if value := durationMS(field(values, key)); value != nil {
			return value
		}
	}
	return nil
}

func parseClockDuration(value string) (float64, error) {
	parts := strings.Split(value, ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("not a clock duration")
	}
	var hours, minutes, seconds float64
	if _, err := fmt.Sscanf(parts[0], "%d", &hours); err != nil {
		return 0, err
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &minutes); err != nil {
		return 0, err
	}
	if _, err := fmt.Sscanf(parts[2], "%f", &seconds); err != nil {
		return 0, err
	}
	return (hours*3600 + minutes*60 + seconds) * 1000, nil
}

func parseTime(value *string) (time.Time, bool) {
	if value == nil {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.RFC3339Nano, *value)
	return parsed, err == nil
}

func int64Ptr(value int64) *int64 { return &value }

func float64Ptr(value float64) *float64 { return &value }
