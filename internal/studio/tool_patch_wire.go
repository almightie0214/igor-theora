package studio

import (
	"bytes"
	"encoding/json"
)

// Missing replacement text is not an explicit deletion. Validate exact nested
// fields before Go zero values can turn an incomplete model request into effects.
func validatePatchWire(raw json.RawMessage) error {
	var files []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &files); err != nil {
		return invalidArgument("patch files are not valid Tool JSON", []ToolFieldIssue{{Name: "files", Issue: "invalid"}})
	}
	for _, f := range files {
		var operation string
		if err := json.Unmarshal(f["operation"], &operation); err != nil {
			return invalidArgument("patch operation is invalid", []ToolFieldIssue{{Name: "operation", Issue: "invalid"}})
		}
		keys := []string{"path", "operation"}
		switch operation {
		case "create":
			keys = append(keys, "content")
		case "update":
			keys = append(keys, "hunks")
		case "delete":
		default:
			return invalidArgument("patch operation is invalid", []ToolFieldIssue{{Name: "operation", Issue: "invalid"}})
		}
		if err := exactPatchFields(f, keys); err != nil {
			return invalidArgument("patch file fields do not match the Tool schema", []ToolFieldIssue{{Name: "files", Issue: "invalid"}})
		}
		if operation == "update" {
			if err := validateHunkWire(f["hunks"]); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateHunkWire(raw json.RawMessage) error {
	var hunks []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &hunks); err != nil {
		return invalidArgument("patch hunks are not valid Tool JSON", []ToolFieldIssue{{Name: "hunks", Issue: "invalid"}})
	}
	for _, h := range hunks {
		if err := exactPatchFields(h, []string{"old", "new"}); err != nil {
			return invalidArgument("patch hunks do not match the Tool schema", []ToolFieldIssue{{Name: "hunks", Issue: "invalid"}})
		}
	}
	return nil
}

func exactPatchFields(fields map[string]json.RawMessage, keys []string) error {
	if len(fields) != len(keys) {
		return ErrConflict
	}
	for _, key := range keys {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return ErrConflict
		}
	}
	return nil
}
