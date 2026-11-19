package lang

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

// The Goal workspace vocabulary has one owner. Every language must carry it, and
// no id may also live in another table of the same language.
func TestWorkspaceVocabulary(t *testing.T) {
	ids := workspaceIDs(t)
	if len(ids) == 0 {
		t.Fatal("empty workspace vocabulary")
	}
	for _, language := range Languages() {
		code := language.Code
		for _, id := range ids {
			if text := Text(code, id); text == "" || code != "ko" && hasHangul(text) {
				t.Errorf("%s: untranslated workspace id %q = %q", code, id, text)
			}
		}
		for file, keys := range otherTables(t, code) {
			for _, id := range ids {
				if keys[id] {
					t.Errorf("%s: %q is also declared in %s", code, id, file)
				}
			}
		}
	}
}

func hasHangul(text string) bool {
	for _, r := range text {
		if r >= '\uac00' && r <= '\ud7a3' {
			return true
		}
	}
	return false
}

func workspaceIDs(t *testing.T) []string {
	t.Helper()
	data, err := fs.ReadFile(tables, "ko/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	var ids map[string]string
	if err := json.Unmarshal(data, &ids); err != nil {
		t.Fatal(err)
	}
	result := make([]string, 0, len(ids))
	for id := range ids {
		result = append(result, id)
	}
	return result
}

func otherTables(t *testing.T, code string) map[string]map[string]bool {
	t.Helper()
	result := map[string]map[string]bool{}
	for _, language := range Languages() {
		if language.Code != code {
			continue
		}
		names, err := fs.Glob(tables, code+"/*.json")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if strings.HasSuffix(name, "/workspace.json") {
				continue
			}
			data, err := fs.ReadFile(tables, name)
			if err != nil {
				t.Fatal(err)
			}
			var area map[string]string
			if err := json.Unmarshal(data, &area); err != nil {
				t.Fatal(err)
			}
			keys := map[string]bool{}
			for id := range area {
				keys[id] = true
			}
			result[name] = keys
		}
	}
	return result
}
