package agent

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestCandidateAssets(t *testing.T) {
	t.Run("complete candidates", checkCandidateFiles)
	t.Run("invalid candidates", checkCandidateInputs)
	t.Run("record failure", checkCandidateRecordFailure)
	t.Run("immutable versions", checkCandidateVersions)
	t.Run("filesystem failures", checkCandidateFilesystemFailures)
	t.Run("link boundaries", checkCandidateLinks)
}

func checkCandidateFiles(t *testing.T) {
	s, p := skillRunSpec(t, "implementer", response(call("save_skill", `{"role":"reviewer","name":"analysis-skill","description":"Read carefully","body":"# Body\n"}`), call("save_tool", `{"name":"check-tool","description":"Checks input","files":[{"path":"src/check.txt","content":"source\n"}]}`)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome, s.RunID = filepath.Join(t.TempDir(), "42"), t.TempDir(), "43"
	var notes []map[string]map[string]string
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note {
			var note map[string]map[string]string
			if json.Unmarshal(data, &note) == nil && note["asset_candidate"] != nil {
				notes = append(notes, note)
			}
		}
		return nil
	}
	result, err := Run(t.Context(), s)
	if err != nil || result.Kind != "submit" || len(notes) != 2 {
		t.Fatalf("result=%+v err=%v notes=%v", result, err, notes)
	}
	checkCandidateBytes(t, s.AssetRoot, notes)
	if got := skillOutput(t, p.requests[1].Items, "save_skill"); !strings.Contains(got, "saved save_skill") {
		t.Fatal(got)
	}
	if entries, err := os.ReadDir(s.AssetHome); err != nil || len(entries) != 0 {
		t.Fatalf("home modified: %v %v", entries, err)
	}
}

func checkCandidateBytes(t *testing.T, root string, notes []map[string]map[string]string) {
	for _, note := range notes {
		a := note["asset_candidate"]
		if a["owner"] != "42" || len(a["digest"]) != 64 {
			t.Fatalf("note=%v", a)
		}
		var dir string
		if a["kind"] == "skill" {
			dir = filepath.Join(root, "skills", "reviewer", "analysis-skill", a["digest"])
			data, err := os.ReadFile(filepath.Join(dir, "analysis-skill.md"))
			if err != nil || string(data) != "---\ndescription: Read carefully\n---\n# Body\n" {
				t.Fatalf("skill=%q err=%v", data, err)
			}
			if got := candidateTestDigest(map[string][]byte{"analysis-skill.md": data}); got != a["digest"] {
				t.Fatalf("digest=%s want=%s", a["digest"], got)
			}
		} else {
			dir = filepath.Join(root, "tools", "check-tool", a["digest"])
			data, err := os.ReadFile(filepath.Join(dir, "src", "check.txt"))
			if err != nil || string(data) != "source\n" {
				t.Fatalf("source=%q err=%v", data, err)
			}
			meta, err := os.ReadFile(filepath.Join(dir, "tool.json"))
			if err != nil {
				t.Fatal(err)
			}
			var value map[string]any
			if json.Unmarshal(meta, &value) != nil || value["name"] != "check-tool" || value["description"] != "Checks input" {
				t.Fatalf("metadata=%s", meta)
			}
			if got := candidateTestDigest(map[string][]byte{"src/check.txt": data, "tool.json": meta}); got != a["digest"] {
				t.Fatalf("digest=%s want=%s", a["digest"], got)
			}
		}
	}
}

func candidateTestDigest(files map[string][]byte) string {
	keys := make([]string, 0, len(files))
	for name := range files {
		keys = append(keys, name)
	}
	if len(keys) == 2 && keys[0] > keys[1] {
		keys[0], keys[1] = keys[1], keys[0]
	}
	h := sha256.New()
	var n [8]byte
	for _, name := range keys {
		binary.BigEndian.PutUint64(n[:], uint64(len(name)))
		h.Write(n[:])
		h.Write([]byte(name))
		binary.BigEndian.PutUint64(n[:], uint64(len(files[name])))
		h.Write(n[:])
		h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func checkCandidateInputs(t *testing.T) {
	invalid := []string{
		`{"name":"bad","description":"x","files":[{"path":"../out","content":"bad"}]}`,
		`{"name":"bad","description":"x","files":[{"path":"tool.json","content":"bad"}]}`,
		`{"name":"bad","description":"x","files":[{"path":"A","content":"a"},{"path":"a","content":"b"}]}`,
		`{"name":"bad","description":"x","files":[{"path":"A/x","content":"a"},{"path":"a/y","content":"b"}]}`,
		`{"name":"bad","description":"x","files":[{"path":"go.mod","content":"bad"}]}`,
		`{"name":"bad","description":"x","files":[{"path":"ok","content":"fine"},{"path":"x","content":null}]}`,
	}
	var calls []codex.Item
	for _, raw := range invalid {
		calls = append(calls, call("save_tool", raw))
	}
	calls = append(calls, call("save_skill", `{"role":"bogus","name":"bad","description":"x","body":"x"}`),
		call("save_skill", `{"role":"reviewer","name":"same","description":"x","body":"new"}`),
		call("save_skill", `{"role":"reviewer","name":"contract","description":"x","body":"new"}`),
		call("save_skill", `{"role":"reviewer","name":"valid","description":"x","body":""}`))
	for i := range calls {
		calls[i].CallID = fmt.Sprintf("invalid-%d", i)
	}
	s, p := skillRunSpec(t, "implementer", response(calls...), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	putSkillText(t, filepath.Join(s.AssetHome, "skills", "reviewer", "same.md"), "existing")
	putSkillText(t, filepath.Join(s.RoleContracts, "reviewer", "skills", "contract.md"), skillFileText("contract", "existing"))
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, item := range calls {
		if out := skillOutput(t, p.requests[1].Items, item.CallID); !strings.HasPrefix(out, "tool_error:") {
			t.Fatalf("accepted invalid input %s: %s", item.Arguments, out)
		}
	}
	if _, err := os.Stat(s.AssetRoot); !os.IsNotExist(err) {
		t.Fatalf("failed input created candidate: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(s.AssetHome, "skills", "reviewer", "same.md"))
	if err != nil || string(data) != "existing" {
		t.Fatalf("home changed: %q %v", data, err)
	}
}

func checkCandidateVersions(t *testing.T) {
	first := `{"name":"test-tool","description":"test","files":[{"path":"a","content":"first"}]}`
	second := `{"name":"test-tool","description":"test","files":[{"path":"a","content":"second"}]}`
	calls := []codex.Item{call("save_tool", first), call("save_tool", first), call("save_tool", second)}
	for i := range calls {
		calls[i].CallID = fmt.Sprintf("version-%d", i)
	}
	s, p := skillRunSpec(t, "implementer", response(calls...), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	s.Sink = func(string, json.RawMessage) error { return nil }
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, item := range calls {
		if out := skillOutput(t, p.requests[1].Items, item.CallID); !strings.HasPrefix(out, "saved ") {
			t.Fatalf("save failed: %s", out)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.AssetRoot, "tools", "test-tool"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("versions=%v err=%v", entries, err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(s.AssetRoot, "tools", "test-tool", entry.Name(), "a"))
		if err != nil {
			t.Fatal(err)
		}
		seen[string(data)] = true
	}
	if !seen["first"] || !seen["second"] {
		t.Fatalf("contents=%v", seen)
	}
}

func checkCandidateFilesystemFailures(t *testing.T) {
	for _, phase := range []string{"write", "rename"} {
		t.Run(phase, func(t *testing.T) { candidateFilesystemFailure(t, phase) })
	}
}

func candidateFilesystemFailure(t *testing.T, phase string) {
	first := call("save_tool", `{"name":"test-tool","description":"test","files":[{"path":"seed","content":"kept"}]}`)
	second := call("save_tool", `{"name":"test-tool","description":"test","files":[{"path":"a","content":"first"},{"path":"b","content":"second"}]}`)
	first.CallID, second.CallID = "seed", "failure"
	s, p := skillRunSpec(t, "implementer", response(first, second), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	notes, reached := 0, false
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note && strings.Contains(string(data), "asset_candidate") {
			notes++
		}
		return nil
	}
	s.assetOps = &assetOps{}
	if phase == "write" {
		s.assetOps.write = func(root *os.Root, name string, data []byte) error {
			if name == "b" {
				first, err := root.ReadFile("a")
				if err != nil || string(first) != "first" {
					t.Fatalf("first staged file: %q %v", first, err)
				}
				if err := root.Mkdir("b", 0700); err != nil {
					t.Fatal(err)
				}
				reached = true
				return root.WriteFile(name, data, 0600)
			}
			return root.WriteFile(name, data, 0600)
		}
	} else {
		count := 0
		s.assetOps.rename = func(root *os.Root, old, next string) error {
			count++
			if count == 2 {
				data, err := root.ReadFile(filepath.Join(old, "b"))
				if err != nil || string(data) != "second" {
					t.Fatalf("staged before rename: %q %v", data, err)
				}
				reached = true
				return root.Rename("missing-staging", next)
			}
			return root.Rename(old, next)
		}
	}
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if !reached || notes != 1 || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "seed"), "saved ") || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "failure"), "tool_error:") {
		t.Fatalf("phase=%s reached=%v notes=%d outputs=%+v", phase, reached, notes, p.requests[1].Items)
	}
	dir := filepath.Join(s.AssetRoot, "tools", "test-tool")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("partial or missing candidates: %v %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, entries[0].Name(), "seed"))
	if err != nil || string(data) != "kept" {
		t.Fatalf("prior candidate changed: %q %v", data, err)
	}
}

func checkCandidateRecordFailure(t *testing.T) {
	s, _ := skillRunSpec(t, "implementer", response(call("save_tool", `{"name":"test-tool","description":"test","files":[{"path":"a","content":"b"}]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note && strings.Contains(string(data), "asset_candidate") {
			return errors.New("record failed")
		}
		return nil
	}
	_, err := Run(t.Context(), s)
	if err == nil || !strings.Contains(err.Error(), "record failed") {
		t.Fatalf("sink failure: %v", err)
	}
	entries, readErr := os.ReadDir(filepath.Join(s.AssetRoot, "tools", "test-tool"))
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("unrecorded candidate visible: %v %v", entries, readErr)
	}
}
