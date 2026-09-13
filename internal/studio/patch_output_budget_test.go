package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func oversizedParentPatch() []PatchFile {
	files := make([]PatchFile, 64)
	for i := range files {
		parts := []string{fmt.Sprintf("root%04d", i)}
		for j := 1; j < 128; j++ {
			parts = append(parts, "abcdefgh")
		}
		files[i] = PatchFile{Path: strings.Join(parts, "/") + "/file", Operation: "create"}
	}
	return files
}

// Source-derived witness exercises the actual receipt encoder and native size
// validator without creating 8192 directories merely to prove amplification.
func TestPatchDirectoryOutputWitness(t *testing.T) {
	files := oversizedParentPatch()
	if err := validatePatch(files); err != nil {
		t.Fatal("witness input rejected", err)
	}
	effects := make([]PatchEffect, len(files))
	for i, f := range files {
		effects[i] = PatchEffect{Path: f.Path, Status: "applied"}
		prefix := ""
		parts := strings.Split(f.Path, "/")
		for _, part := range parts[:len(parts)-1] {
			prefix = filepath.Join(prefix, part)
			effects[i].Directories = append(effects[i].Directories, prefix)
		}
	}
	raw, err := json.Marshal(effects)
	if err != nil {
		t.Fatal(err)
	}
	r := ToolResult{}
	fileToolResult(ToolCall{Tool: "workspace.patch"}, &r, raw, nil)
	if r.Status != ToolSucceeded || validateToolResultText(string(r.Output), "") == nil {
		t.Fatal("witness did not exceed native result contract")
	}
	request, _ := json.Marshal(files)
	t.Logf("accepted input bytes=%d; actual encoded effect output bytes=%d; native limit=%d", len(request), len(raw), MaxToolSourceBytes)
}

func TestPatchOutputPreflightRejectsBeforeMutation(t *testing.T) {
	s, call, workspace := fileEffectFixture(t)
	call.Tool, call.Files = "workspace.patch", oversizedParentPatch()
	for i := 0; i < 2; i++ {
		r, err := s.DispatchTool(context.Background(), call)
		if err != nil || r.Status != ToolFailed || r.FileEffect.State != "none" {
			t.Fatalf("preflight: %+v %v", r, err)
		}
		if r.Error != errPatchOutputBudget.Error() {
			t.Fatal(r.Error)
		}
		if err := validateToolResultText(string(r.Output), ""); err != nil {
			t.Fatal("failure cannot continue", err)
		}
	}
	entries, err := os.ReadDir(workspace)
	if err != nil || len(entries) != 0 {
		t.Fatal("mutation before output preflight", entries, err)
	}
	var boundaries int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_file_boundaries`).Scan(&boundaries); err != nil || boundaries != 0 {
		t.Fatal("mutation intent before rejection", boundaries, err)
	}
}

func TestPatchOutputBudgetEscapingAndErrorReserve(t *testing.T) {
	files := []PatchFile{{Path: "quoted\"/control\n/file", Operation: "create"}}
	if err := validatePatchOutputBudget(files); err != nil {
		t.Fatal(err)
	}
	full := strings.Repeat("가", MaxToolOutputBytes)
	message, truncated := patchErrorText(errors.New(full))
	if !truncated || len(message) > MaxToolOutputBytes || !utf8.ValidString(message) {
		t.Fatal("invalid bounded diagnostic")
	}
	effects := []PatchEffect{{Path: files[0].Path, Status: "effect_unknown", Error: message, ErrorTruncated: truncated, Directories: []string{"quoted\"", filepath.Join("quoted\"", "control\n")}}}
	raw, _ := json.Marshal(effects)
	if err := validateToolResultText(string(raw), ""); err != nil {
		t.Fatal("escaped error exceeded native contract", err)
	}
}

func TestPatchBoundedDiagnosticPreservesOriginalError(t *testing.T) {
	full := strings.Repeat("가", MaxToolOutputBytes)
	trace := &fileEffectTrace{effect: FileEffect{State: "none"}, record: func(string, string) error { return errors.New(full) }}
	ctx := context.WithValue(context.Background(), fileEffectKey{}, trace)
	raw, err := patchWorkspace(ctx, t.TempDir(), []PatchFile{{Path: "new", Operation: "create"}})
	if err == nil {
		t.Fatal("expected injected refusal")
	}
	r := ToolResult{FileEffect: &trace.effect}
	fileToolResult(ToolCall{Tool: "workspace.patch"}, &r, raw, err)
	if r.Error != full || r.Status != ToolFailed {
		t.Fatal("original failure lost")
	}
	var effects []PatchEffect
	if err := json.Unmarshal(r.Output, &effects); err != nil {
		t.Fatal(err)
	}
	if len(effects) != 1 || !effects[0].ErrorTruncated || !utf8.ValidString(effects[0].Error) {
		t.Fatal("invalid diagnostic projection")
	}
	if err := validateToolResultText(string(r.Output), ""); err != nil {
		t.Fatal("unusable native failure", err)
	}
}
