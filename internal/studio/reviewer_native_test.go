package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
)

func TestReviewerDiffPagesFixedObjects(t *testing.T) {
	repo := candidateTempDir(t)
	worktreeGit(t, repo, "init", "-q")
	candidateWrite(t, repo, "source.txt", "base\n")
	candidateCommit(t, repo)
	p := &ReviewerPacket{Head: strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))}
	candidateWrite(t, repo, "source.txt", strings.Repeat("candidate line\n", 5000)+"tail\n")
	candidateCommit(t, repo)
	p.Commit = strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	want, err := reviewerGit(t.Context(), repo, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--binary", "--full-index", "--no-renames", p.Head, p.Commit, "--")
	if err != nil || len(want) <= MaxToolOutputBytes {
		t.Fatal("large diff fixture", err)
	}
	candidateWrite(t, repo, "source.txt", "unrelated later head\n")
	candidateCommit(t, repo)
	var got []byte
	for offset := 0; offset < len(want); offset += MaxToolOutputBytes {
		part, err := reviewerToolSource(t.Context(), repo, p, ToolCall{Tool: "workspace.diff", Offset: offset, Limit: MaxToolOutputBytes})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, part...)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("diff lost its tail or read current HEAD")
	}
	if _, err := reviewerToolSource(t.Context(), repo, p, ToolCall{Tool: "workspace.diff", Path: "../private", Limit: 1}); err == nil {
		t.Fatal("path escape accepted")
	}
	for _, args := range []string{`{"path":"","offset":0}`, `{"path":"","offset":0,"limit":0}`, `{"path":"","offset":-1,"limit":1}`, `{"path":"","offset":0,"limit":32769}`, `{"path":"","offset":0,"limit":1,"head":"other"}`} {
		if _, err := decodeNativeTool(InvocationToolCall{Name: "workspace.diff", Arguments: json.RawMessage(args)}); err == nil {
			t.Fatal("invalid diff arguments", args)
		}
	}
}

func TestReviewerNativeDiffAndOwnReceipt(t *testing.T) {
	s, c := reviewerFixture(t)
	var crew map[string]any
	_ = json.Unmarshal([]byte(c.Crew.content), &crew)
	crew["Tools"] = []string{"workspace.read", "workspace.diff", "source.read"}
	raw, _ := json.Marshal(crew)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := s.AdmitReviewer(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(nativeToolDefinitions([]string{"workspace.diff"})) != 1 {
		t.Fatal("diff not advertised")
	}
	call, err := decodeNativeTool(InvocationToolCall{Invocation: "inv", ID: "diff", Name: "workspace.diff", Arguments: json.RawMessage(`{"path":"","offset":0,"limit":32768}`)})
	if err != nil {
		t.Fatal(err)
	}
	call.Run, call.Lane = m.ID, m.Admission.Lane
	result, err := s.DispatchTool(t.Context(), call)
	if err != nil || result.Status != ToolSucceeded || !strings.Contains(string(result.Output), "+implementation") {
		t.Fatal(result, err)
	}
	read := ToolCall{Run: m.ID, Lane: m.Admission.Lane, Invocation: "inv", ID: "read", Tool: "workspace.read", Path: "source.txt"}
	result, err = s.DispatchTool(t.Context(), read)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal(result, err)
	}
	read.ID, read.Tool, read.Source, read.Path, read.Limit = "reopen", "source.read", "read", "", 32768
	result, err = s.DispatchTool(t.Context(), read)
	if err != nil || result.Status != ToolSucceeded || string(result.Output) != "implementation" {
		t.Fatal("own receipt unreadable", result, err)
	}
}

func TestReviewerNativeReadReopensLargeExactSource(t *testing.T) {
	source := gateFixtureSource + "\n//" + strings.Repeat("x", MaxToolOutputBytes) + "tail\n"
	s, c := reviewerFixtureSource(t, source)
	m, err := s.AdmitReviewer(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	definition := nativeToolDefinitions([]string{"workspace.read"})[0]
	if !strings.Contains(string(definition.Schema), `"offset"`) || !strings.Contains(string(definition.Schema), `"limit"`) {
		t.Fatal("native read does not advertise bounds")
	}
	var actual strings.Builder
	for offset := 0; offset < len(source); offset += MaxToolOutputBytes {
		args, _ := json.Marshal(map[string]any{"path": "cmd/structurecheck/main.go", "offset": offset, "limit": MaxToolOutputBytes})
		call, err := decodeNativeTool(InvocationToolCall{Invocation: "inv", ID: string(args), Name: "workspace.read", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		call.Lane, call.Run = m.Admission.Lane, m.ID
		r, err := s.DispatchTool(context.Background(), call)
		if err != nil || r.Status != ToolSucceeded || r.Truncated {
			t.Fatal("native exact read", r, err)
		}
		actual.Write(r.Output)
	}
	if actual.String() != source {
		t.Fatal("native source lost its tail")
	}
}

func TestReviewerNativeReadRejectsInvalidBounds(t *testing.T) {
	for _, args := range []string{
		`{"path":"x","offset":1}`, `{"path":"x","limit":2}`,
		`{"path":"x","offset":-1,"limit":2}`, `{"path":"x","offset":0,"limit":0}`,
		`{"path":"x","offset":0,"limit":32769}`, `{"path":"x","offset":null,"limit":2}`,
	} {
		if _, err := decodeNativeTool(InvocationToolCall{Name: "workspace.read", Arguments: json.RawMessage(args)}); err == nil {
			t.Fatal("invalid range accepted", args)
		}
	}
}
