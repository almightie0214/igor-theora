package studio

import (
	"encoding/json"
	"slices"
)

var reviewerFileColumns = []string{"path", "position.line", "position.column", "logical_lines", "test", "functions"}
var reviewerFunctionColumns = []string{"identity", "position.line", "position.column", "logical_lines", "cyclomatic_complexity", "nesting_depth", "literal"}

// The sealed stdout remains byte-exact in ReviewerPacket. Repeated metric keys
// are encoded once as column names for model context; every metric, position,
// finding, exception and unknown report field remains present. This is a lossless
// display projection, not a smaller report, larger context limit or new authority.
func reviewerReportEvidence(data []byte) reviewerEvidence {
	var report map[string]json.RawMessage
	if json.Unmarshal(data, &report) != nil || report["files"] == nil {
		return reviewerEvidenceText(data)
	}
	if report["file_columns"] != nil || report["function_columns"] != nil {
		return reviewerEvidenceText(data)
	}
	var files []map[string]json.RawMessage
	if json.Unmarshal(report["files"], &files) != nil {
		return reviewerEvidenceText(data)
	}
	for _, file := range files {
		if raw, ok := file["functions"]; ok {
			file["functions"] = reviewMetricRows(raw, reviewerFunctionColumns)
		}
	}
	raw, err := json.Marshal(files)
	if err != nil {
		return reviewerEvidenceText(data)
	}
	report["files"] = reviewMetricRows(raw, reviewerFileColumns)
	report["file_columns"], _ = json.Marshal(reviewerFileColumns)
	report["function_columns"], _ = json.Marshal(reviewerFunctionColumns)
	raw, err = json.Marshal(report)
	if err != nil || len(raw) >= len(data) {
		return reviewerEvidenceText(data)
	}
	return reviewerEvidence{Encoding: "structural-report-rows (arrays use column names; objects retain named fields)", Text: string(raw)}
}

func reviewMetricRows(raw json.RawMessage, columns []string) json.RawMessage {
	var records []map[string]json.RawMessage
	if json.Unmarshal(raw, &records) != nil {
		return raw
	}
	rows := make([]json.RawMessage, 0, len(records))
	for _, record := range records {
		rows = append(rows, reviewMetricRow(record, columns))
	}
	// Preserve null separately from [] so round-trip decoding loses no information.
	if records == nil {
		return raw
	}
	out, err := json.Marshal(rows)
	if err != nil {
		return raw
	}
	return out
}

func reviewMetricRow(record map[string]json.RawMessage, columns []string) json.RawMessage {
	row := make([]json.RawMessage, 0, len(columns))
	var position map[string]json.RawMessage
	positionErr := json.Unmarshal(record["position"], &position)
	exact := len(record) == len(columns)-1 && positionErr == nil && len(position) == 2 && position["line"] != nil && position["column"] != nil
	for key := range record {
		if key != "position" && !slices.Contains(columns, key) {
			exact = false
		}
	}
	for _, key := range columns {
		value := record[key]
		switch key {
		case "position.line":
			value = position["line"]
		case "position.column":
			value = position["column"]
		}
		row = append(row, value)
	}
	encoded, _ := json.Marshal(record)
	if exact {
		encoded, _ = json.Marshal(row)
	}
	return encoded
}
