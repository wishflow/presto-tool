package history

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeDTOAndPagination(t *testing.T) {
	raw := []byte(`{
  "queryId":"q-1",
  "state":"FINISHED",
  "queryType":"SELECT",
  "query":"select 1",
  "session":{"user":"alice","source":null,"catalog":"hive","schema":null,"resourceGroupId":"adhoc"},
  "queryStats":{"createTime":"2026-12-28T10:00:00Z","executionStartTime":"2026-12-28T10:00:01Z","endTime":"2026-12-28T10:00:03Z","elapsedTime":"3s","queuedTime":"200ms","analysisTime":"100ms","planningTime":"250ms","executionTime":"2.6s","totalCpuTime":"900ms","totalScheduledTime":"2s","processedInputDataSize":"1.5MB","processedInputPositions":12,"outputDataSize":"128B","outputPositions":2},
  "updateType":null,"updateCount":null,
  "output":{"catalogName":"hive","schema":"reporting","table":"result_table"},"fieldNames":["result_count"],"referencedTables":[{},{}],
  "outputStage":{"stageId":"0","state":"FINISHED","done":true,"plan":{"root":{"id":"output"}},"stageStats":{"totalDrivers":14,"queuedDrivers":0,"runningDrivers":0,"completedDrivers":14,"rawInputDataSize":"2KB","rawInputPositions":12,"outputDataSize":"128B","outputPositions":2,"totalCpuTime":"900ms","totalScheduledTime":"2s","getSplitDistribution":{"count":2,"min":5,"max":9}},"tasks":[
    {"taskStatus":{"taskId":"0.0.0","state":"FINISHED","nodeId":"n1"},"host":"host-1","stats":{"createTime":"2026-12-28T10:00:01Z","firstStartTime":"2026-12-28T10:00:01Z","lastStartTime":"2026-12-28T10:00:01Z","lastEndTime":"2026-12-28T10:00:02Z","elapsedTime":"1s","totalCpuTime":"300ms","totalDrivers":5}},
    {"taskStatus":{"taskId":"0.0.1","state":"FINISHED","nodeId":"n2"},"host":"host-2","stats":{"createTime":"2026-12-28T10:00:01Z","firstStartTime":"2026-12-28T10:00:02Z","lastStartTime":"2026-12-28T10:00:02Z","lastEndTime":"2026-12-28T10:00:03Z","elapsedTime":"1s","totalCpuTime":"600ms","totalDrivers":9}}
  ],"subStages":[]}
}`)
	dto, err := Normalize(raw, "q-1")
	if err != nil {
		t.Fatal(err)
	}
	if dto.QueryID != "q-1" || dto.Summary.State == nil || *dto.Summary.State != "FINISHED" {
		t.Fatalf("unexpected query summary: %#v", dto.Summary)
	}
	if dto.Summary.Source != nil || dto.Summary.Schema != nil {
		t.Fatal("explicit source nulls must remain null pointers")
	}
	if dto.Summary.ElapsedMS == nil || *dto.Summary.ElapsedMS != 3000 {
		t.Fatalf("elapsed_ms = %v, want 3000", dto.Summary.ElapsedMS)
	}
	if dto.Summary.PlanningMS == nil || *dto.Summary.PlanningMS != 250 {
		t.Fatalf("planning_ms = %v, want 250", dto.Summary.PlanningMS)
	}
	if dto.Summary.ProcessedInputBytes == nil || *dto.Summary.ProcessedInputBytes != 1_500_000 {
		t.Fatalf("processed_input_bytes = %v, want 1500000", dto.Summary.ProcessedInputBytes)
	}
	if len(dto.Stages) != 1 || dto.Stages[0].TotalDrivers == nil || *dto.Stages[0].TotalDrivers != 14 {
		t.Fatalf("unexpected stages: %#v", dto.Stages)
	}
	if len(dto.Splits) != 1 || string(dto.Splits[0].SplitDistribution) != `{"count":2,"min":5,"max":9}` {
		t.Fatalf("unexpected split distribution: %#v", dto.Splits)
	}
	if len(dto.Tasks) != 2 || dto.Tasks[0].TaskID == nil || *dto.Tasks[0].TaskID != "0.0.0" {
		t.Fatalf("unexpected task timeline: %#v", dto.Tasks)
	}
	if dto.Tasks[0].State == nil || *dto.Tasks[0].State != "FINISHED" || dto.Tasks[0].TotalDrivers == nil || *dto.Tasks[0].TotalDrivers != 5 {
		t.Fatalf("task status/stats were not normalized: %#v", dto.Tasks[0])
	}
	if dto.Summary.OutputCatalog == nil || *dto.Summary.OutputCatalog != "hive" || dto.Summary.OutputTable == nil || *dto.Summary.OutputTable != "result_table" || dto.Summary.ReferencedTableCount == nil || *dto.Summary.ReferencedTableCount != 2 {
		t.Fatalf("unexpected result metadata: %#v", dto.Summary)
	}
	selected, err := dto.Select([]string{"tasks", "summary"}, 1, 10, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Warnings == nil {
		t.Fatal("empty warnings must encode as an empty list, not null")
	}
	taskPage := selected.Sections["tasks"].(Page[TaskTimeline])
	if taskPage.Total != 2 || len(taskPage.Items) != 1 || *taskPage.Items[0].TaskID != "0.0.1" {
		t.Fatalf("unexpected task pagination: %#v", taskPage)
	}
	encoded, err := json.Marshal(selected)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"source":null`, `"schema":null`, `"update_type":null`, `"update_count":null`} {
		if !strings.Contains(string(encoded), key) {
			t.Fatalf("encoded DTO missing null-preserving field %s: %s", key, encoded)
		}
	}
}

func TestNormalizeMissingOutputStage(t *testing.T) {
	dto, err := Normalize([]byte(`{"queryId":"ddl-1","state":"FINISHED","queryStats":{},"outputStage":null}`), "ddl-1")
	if err != nil {
		t.Fatal(err)
	}
	if dto.Summary.OutputStagePresent {
		t.Fatal("null outputStage must be absent")
	}
	if len(dto.Warnings) != 1 || dto.Warnings[0] != "missing_output_stage" {
		t.Fatalf("warnings = %#v", dto.Warnings)
	}
	if string(dto.Plan) != "null" || len(dto.Stages) != 0 || len(dto.Tasks) != 0 {
		t.Fatalf("missing output stage must stay empty: %#v", dto)
	}
}

func TestNormalizeAliasAndMissingStatsWarnings(t *testing.T) {
	dto, err := Normalize([]byte(`{"queryId":"actual","state":"RUNNING"}`), "requested")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"missing_output_stage", "missing_query_stats"}
	if len(dto.Warnings) != len(want) {
		t.Fatalf("warnings = %#v", dto.Warnings)
	}
	for i := range want {
		if dto.Warnings[i] != want[i] {
			t.Fatalf("warnings = %#v, want %#v", dto.Warnings, want)
		}
	}
	if dto.QueryID != "actual" || dto.QueryRef != "requested" || dto.Summary.QueryRef != "requested" {
		t.Fatalf("canonical query ID/reference not preserved: %#v", dto)
	}
}
