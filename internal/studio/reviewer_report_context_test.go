package studio

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestReviewerReportProjectionRoundTrips(t *testing.T) {
	raw := []byte(`{"schema_version":1,"files":[{"path":"a.go","position":{"line":1,"column":1},"logical_lines":4,"test":false,"functions":[{"identity":"f","position":{"line":2,"column":1},"logical_lines":3,"cyclomatic_complexity":1,"nesting_depth":0,"literal":false}]}],"findings":[{"severity":"soft","detail":"retain entire warning"}],"exceptions":[{"reason":"retain exception"}],"errors":[],"extra":{"retained":true}}`)
	// Real report validation is optional local input, never production configuration.
	if path := os.Getenv("THEORA_TEST_GATE_REPORT"); path != "" {
		var err error
		raw, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	assertReviewerReportRoundTrip(t, raw)
	assertReviewerReportCatalogCapacity(t, raw)
	var extra map[string]any
	if err := json.Unmarshal(raw, &extra); err != nil {
		t.Fatal(err)
	}
	files := extra["files"].([]any)
	files[0].(map[string]any)["additional_file_detail"] = "must survive"
	files[0].(map[string]any)["functions"].([]any)[0].(map[string]any)["additional_function_detail"] = []any{"must", "survive"}
	withExtra, _ := json.Marshal(extra)
	assertReviewerReportRoundTrip(t, withExtra)
}

func assertReviewerReportCatalogCapacity(t *testing.T, raw []byte) {
	t.Helper()
	p := &ReviewerPacket{Report: ReviewerGateReport{Stdout: raw}}
	projected, err := reviewerContext(p)
	if err != nil {
		t.Fatal(err)
	}
	r, model := capacityFixture()
	window := int64(272000)
	model.Context.Window = &window
	r.Content = []InvocationContent{{ID: "review-evidence", Kind: "text", Role: "user", Text: string(projected)}}
	wire, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := measureCodexCapacity(r, wire, model)
	if err != nil {
		t.Fatal("lossless report does not fit observed catalog window", observation, err)
	}
	t.Logf("encoded report context: %d bytes, estimated %d input tokens, %d reserved / %d window", observation.EnvelopeBytes, observation.EstimatedInputTokens, observation.ReserveTokens, observation.ContextTokens)
}

func assertReviewerReportRoundTrip(t *testing.T, raw []byte) {
	t.Helper()
	original := bytes.Clone(raw)
	evidence := reviewerReportEvidence(raw)
	var before, after map[string]any
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(evidence.Text), &after); err != nil {
		t.Fatal(err)
	}
	if columns, ok := after["file_columns"].([]any); ok {
		functionColumns := after["function_columns"].([]any)
		files := restoreMetricObjects(after["files"], columns)
		for _, file := range files.([]any) {
			f := file.(map[string]any)
			f["functions"] = restoreMetricObjects(f["functions"], functionColumns)
		}
		after["files"] = files
		delete(after, "file_columns")
		delete(after, "function_columns")
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("lossless projection dropped report evidence")
	}
	if !bytes.Equal(original, raw) {
		t.Fatal("sealed input bytes changed")
	}
	t.Logf("full report %d bytes -> model report %d bytes, all values round-trip", len(raw), len(evidence.Text))
	if len(raw) > 500000 && len(evidence.Text) > len(raw)/2 {
		t.Fatal("repository report still repeats large metric keys")
	}
}

func restoreMetricObjects(value any, columns []any) any {
	rows, ok := value.([]any)
	if !ok {
		return value
	}
	for i, row := range rows {
		values, ok := row.([]any)
		if !ok {
			continue
		}
		record := map[string]any{}
		for j, column := range columns {
			key := column.(string)
			if field, ok := strings.CutPrefix(key, "position."); ok {
				if record["position"] == nil {
					record["position"] = map[string]any{}
				}
				record["position"].(map[string]any)[field] = values[j]
			} else {
				record[key] = values[j]
			}
		}
		rows[i] = record
	}
	return rows
}
