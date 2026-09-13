package studio

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var errPatchOutputBudget = errors.New("patch directory effect output exceeds native result budget")

// Budget the worst case before I/O: every create parent is new, including
// shared/existing prefixes. JSON escaping is counted exactly for paths. Only one
// file can fail (the batch stops); reserve its bounded diagnostic at worst-case
// JSON escaping, without truncating any directory or file effect evidence.
func validatePatchOutputBudget(files []PatchFile) error {
	total := 2 + 6*MaxToolOutputBytes + 256
	for _, f := range files {
		raw, _ := json.Marshal(PatchEffect{Path: f.Path, Status: "effect_unknown"})
		total += len(raw) + 1
		if total > MaxToolSourceBytes {
			return errPatchOutputBudget
		}
		if f.Operation != "create" {
			continue
		}
		total += len(`,"directories":[]`)
		prefix := ""
		parts := strings.Split(f.Path, "/")
		for _, part := range parts[:len(parts)-1] {
			prefix = filepath.Join(prefix, part)
			raw, _ := json.Marshal(prefix)
			total += len(raw) + 1
			if total > MaxToolSourceBytes {
				return errPatchOutputBudget
			}
		}
	}
	return nil
}

// The full failure remains in ToolResult.Error and the file-owner return record.
// This bounded native diagnostic leaves every effect path/status intact.
func patchErrorText(err error) (string, bool) {
	text := strings.ToValidUTF8(err.Error(), "\uFFFD")
	if len(text) <= MaxToolOutputBytes {
		return text, false
	}
	text = text[:MaxToolOutputBytes]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text, true
}
