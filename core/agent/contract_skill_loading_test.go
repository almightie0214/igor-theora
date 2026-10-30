package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"log/slog"
	"os"

	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSkillLoading(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"SkillsListedAndLoaded", checkSkillsListedAndLoaded},
		{"SkillFilesInvalidSkipped", checkSkillFilesInvalidSkipped},
		{"SkillArgumentsRejected", checkSkillArgumentsRejected},
		{"MergedSelectedSkills", checkMergedSelectedSkills},
		{"SelectionCancellation", checkSkillSelectionCancellation},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSkillsListedAndLoaded(t *testing.T) {
	t.Parallel()
	first := call("skill", `{"name":"alpha"}`)
	first.CallID = "first"
	second := call("skill", `{"name":"alpha"}`)
	second.CallID = "second"
	other := call("skill", `{"name":"zulu"}`)
	other.CallID = "other"
	unknown := call("skill", `{"name":"absent"}`)
	unknown.CallID = "unknown"
	bad := call("skill", `{"name":"alpha","path":"anything"}`)
	bad.CallID = "bad"
	s, p := skillRunSpec(t, "implementer", response(first), response(second, other, unknown, bad), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	contract := s.Instructions
	s.Lessons = "# Lessons\nLesson at the end."
	s.Delegate = func(context.Context, []Lane) (string, error) { return "", nil }
	s.RecordDecision = func(context.Context, string, Decision) (string, error) { return "D1", nil }
	s.WaitAnswer = func(context.Context) (bool, string, error) { return false, "", nil }
	s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) { return 1, nil }
	file := filepath.Join(s.RoleContracts, s.Role, "skills", "alpha.md")
	body := "# Alpha\n원문 그대로.\n\n"
	putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "skills", "zulu.md"), skillFileText("Last situation", "Zulu body\n"))
	putSkillText(t, file, skillFileText("First situation", body))
	p.before = func() {
		if len(p.requests) == 1 {
			if err := os.WriteFile(file, []byte(skillFileText("Changed situation", "New body\n")), 0600); err != nil {
				t.Error(err)
				p.err = err
			}
		}
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || len(p.requests) != 3 {
		t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
	}
	block := "# Skills\n\nEach skill below is guidance for one situation. When your current step matches a description, call skill with that name; the guidance returns as the tool result. Skills add no tools or permissions, and the role contract above takes precedence.\n\n- alpha: First situation\n- zulu: Last situation"
	want := contract + "\n\n" + roleToolText(s.Role) + "\n\n" + block + languageSection() + "\n\n" + s.Lessons
	for _, req := range p.requests {
		if req.Instructions != want {
			t.Fatalf("instructions differ: %q", req.Instructions)
		}
	}
	assertSkillSchema(t, p.requests[0].Tools, []string{"alpha", "zulu"})
	if got := skillOutput(t, p.requests[1].Items, "first"); got != body {
		t.Fatalf("first body=%q", got)
	}
	if got := skillOutput(t, p.requests[2].Items, "second"); got != body {
		t.Fatalf("same run read changed file: %q", got)
	}
	if got := skillOutput(t, p.requests[2].Items, "other"); got != "Zulu body\n" {
		t.Fatalf("other body=%q", got)
	}
	if got := skillOutput(t, p.requests[2].Items, "unknown"); got != `tool_error: unknown skill "absent"; available: alpha, zulu` {
		t.Fatalf("unknown error=%q", got)
	}
	if got := skillOutput(t, p.requests[2].Items, "bad"); got != `tool_error: unknown argument "path"` {
		t.Fatalf("argument error=%q", got)
	}
	p.before, p.requests = nil, nil
	p.responses = []codex.Response{response(first), response(call("submit", `{"summary":"done","tests_run":[]}`))}
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if got := skillOutput(t, p.requests[1].Items, "first"); got != "New body\n" {
		t.Fatalf("next run body=%q", got)
	}
	if !strings.Contains(p.requests[0].Instructions, "- alpha: Changed situation\n") {
		t.Fatal("next run did not refresh description")
	}
}

func checkSkillFilesInvalidSkipped(t *testing.T) {
	t.Parallel()
	invalid := map[string]string{
		"aa-first":   "--\ndescription: text\n---\nbody",
		"ab-second":  "---\ntext\n---\nbody",
		"ac-third":   "---\ndescription: text\n--\nbody",
		"ad-missing": skillFileText("", "body"),
		"ae-long":    skillFileText(strings.Repeat("한", 201), "body"),
		"af-newline": skillFileText("line\nline", "body"),
		"ag-return":  skillFileText("line\rline", "body"),
		"Bad_Name":   skillFileText("text", "body"),
		"ah-body":    skillFileText("text", strings.Repeat("한", 16001)),
		"ai-empty":   skillFileText("text", ""),
	}
	s, p := skillRunSpec(t, "implementer", response(call("skill", `{"name":"zz-valid"}`)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.Delegate = func(context.Context, []Lane) (string, error) { return "", nil }
	s.RecordDecision = func(context.Context, string, Decision) (string, error) { return "D1", nil }
	s.WaitAnswer = func(context.Context) (bool, string, error) { return false, "", nil }
	s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) { return 1, nil }
	dir := filepath.Join(s.RoleContracts, s.Role, "skills")
	for name, text := range invalid {
		putSkillText(t, filepath.Join(dir, name+".md"), text)
	}
	putSkillText(t, filepath.Join(dir, "zz-valid.md"), skillFileText(strings.Repeat("한", 200), strings.Repeat("한", 16000)))
	var log bytes.Buffer
	s.Logger = slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	assertSkillSchema(t, p.requests[0].Tools, []string{"zz-valid"})
	if got := skillOutput(t, p.requests[1].Items, "skill"); got != strings.Repeat("한", 16000) {
		t.Fatalf("valid rune-limit body length=%d", len(got))
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != len(invalid) {
		t.Fatalf("warnings=%s", log.String())
	}
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record["level"] != "WARN" || record["msg"] != "role skill skipped" || record["role"] != "implementer" || record["file"] == "" || record["reason"] == "" {
			t.Fatalf("warning=%s", line)
		}
	}
	t.Run("all skill files", testSkillFileLimit)
}

func checkSkillArgumentsRejected(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{}`, `null`, `{"name":null}`, `{"name":3}`, `{"name":""}`, `{"name":"alpha"} {}`, `{"path":"alpha"}`} {
		t.Run(raw, func(t *testing.T) {
			s, p := skillRunSpec(t, "implementer", response(call("skill", raw)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "skills", "alpha.md"), skillFileText("text", "body"))
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			if got := skillOutput(t, p.requests[1].Items, "skill"); !strings.HasPrefix(got, "tool_error:") {
				t.Fatalf("invalid argument accepted: %s", got)
			}
		})
	}
}

func testSkillFileLimit(t *testing.T) {
	s, p := skillRunSpec(t, "implementer", response(call("skill", `{"name":"skill-20"}`)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.Delegate = func(context.Context, []Lane) (string, error) { return "", nil }
	s.RecordDecision = func(context.Context, string, Decision) (string, error) { return "D1", nil }
	s.WaitAnswer = func(context.Context) (bool, string, error) { return false, "", nil }
	s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) { return 1, nil }
	var names []string
	for i := 0; i < 21; i++ {
		name := fmt.Sprintf("skill-%02d", i)
		putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "skills", name+".md"), skillFileText("text", "body"))
		names = append(names, name)
	}
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	assertSkillSchema(t, p.requests[0].Tools, names)
	if got := skillOutput(t, p.requests[1].Items, "skill"); got != "body" {
		t.Fatal(got)
	}
	if !strings.Contains(p.requests[0].Instructions, "- skill-20: text") {
		t.Fatal("21st skill missing from instructions")
	}
}

func checkMergedSelectedSkills(t *testing.T) {
	alpha, candidate := call("skill", `{"name":"alpha"}`), call("skill", `{"name":"candidate"}`)
	alpha.CallID, candidate.CallID = "alpha", "candidate"
	s, p := skillRunSpec(t, "implementer", response(alpha, candidate), response(roleEnd("implementer")))
	s.AssetHome, s.AssetRoot = t.TempDir(), t.TempDir()
	s.Delegate = func(context.Context, []Lane) (string, error) { return "", nil }
	s.RecordDecision = func(context.Context, string, Decision) (string, error) { return "D1", nil }
	s.WaitAnswer = func(context.Context) (bool, string, error) { return false, "", nil }
	s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) { return 1, nil }
	contract := filepath.Join(s.RoleContracts, s.Role, "skills", "alpha.md")
	putSkillText(t, contract, skillFileText("contract description", "contract body"))
	putSkillText(t, filepath.Join(s.AssetHome, "skills", s.Role, "alpha.md"), skillFileText("home description", "home body"))
	putSkillText(t, filepath.Join(s.AssetHome, "skills", s.Role, "home.md"), skillFileText("home only", "home"))
	data := []byte(skillFileText("candidate description", "candidate body"))
	digest := assetDigest(map[string][]byte{"candidate.md": data})
	putSkillText(t, filepath.Join(s.AssetRoot, "skills", s.Role, "candidate", digest, "candidate.md"), string(data))
	old := []byte(skillFileText("old candidate", "old body"))
	oldDigest := assetDigest(map[string][]byte{"candidate.md": old})
	putSkillText(t, filepath.Join(s.AssetRoot, "skills", s.Role, "candidate", oldDigest, "candidate.md"), string(old))
	s.SkillVersions = func(context.Context) (map[string]string, error) { return map[string]string{"candidate": digest}, nil }
	s.SelectSkills = func(ctx context.Context, skills []Skill) ([]string, error) {
		if len(skills) != 3 || skills[0].Name != "alpha" || skills[0].Description != "contract description" || skills[1].Name != "candidate" || skills[2].Name != "home" {
			t.Fatalf("merged candidates: %+v", skills)
		}
		return []string{"candidate", "alpha"}, nil
	}
	if _, err := RequestFrame(&s); err != nil {
		t.Fatal(err)
	}
	if len(s.fixedSkills) != 2 || s.fixedSkills[0].Source != "theora" || s.fixedSkills[1].Source != "candidate" || s.fixedSkills[1].Digest != digest {
		t.Fatalf("fixed provenance: %+v", s.fixedSkills)
	}
	p.before = func() {
		if len(p.requests) == 1 {
			if err := os.WriteFile(contract, []byte(skillFileText("changed", "changed body")), 0600); err != nil {
				t.Error(err)
				p.err = err
			}
		}
	}
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	assertSkillSchema(t, p.requests[0].Tools, []string{"alpha", "candidate"})
	if strings.Contains(p.requests[0].Instructions, "home only") || skillOutput(t, p.requests[1].Items, "alpha") != "contract body" {
		t.Fatal("selected snapshot did not retain contract body")
	}
	if got := skillOutput(t, p.requests[1].Items, "candidate"); got != "candidate body" {
		t.Fatalf("recorded candidate body: %q", got)
	}
}

func checkSkillSelectionCancellation(t *testing.T) {
	s, p := skillRunSpec(t, "implementer", response(roleEnd("implementer")))
	putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "skills", "alpha.md"), skillFileText("select", "body"))
	ctx, cancel := context.WithCancel(t.Context())
	s.SelectSkills = func(ctx context.Context, _ []Skill) ([]string, error) {
		cancel()
		return nil, ctx.Err()
	}
	_, err := Run(ctx, s)
	assertFailure(t, err, "interrupted")
	if len(p.requests) != 0 {
		t.Fatal("cancelled selection sent a model request")
	}
}

func assertSkillSchema(t *testing.T, tools []codex.ToolSpec, names []string) {
	last := tools[len(tools)-1]
	if last.Name != "skill" || last.Description != "Load one listed skill's guidance by name; the text returns as the tool result." {
		t.Fatalf("last tool=%+v", last)
	}
	var schema struct {
		Required   []string `json:"required"`
		Additional bool     `json:"additionalProperties"`
		Properties map[string]struct {
			Type string   `json:"type"`
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(last.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(schema.Required, []string{"name"}) || schema.Additional || len(schema.Properties) != 1 || schema.Properties["name"].Type != "string" || !reflect.DeepEqual(schema.Properties["name"].Enum, names) {
		t.Fatalf("schema=%s", last.Parameters)
	}
	if !reflect.DeepEqual(tools[:len(tools)-1], toolSpecs("implementer")) {
		t.Fatal("skill changed existing tools")
	}
}
