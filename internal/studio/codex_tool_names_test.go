package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func toolNamePolicyRequest(t *testing.T) InvocationRequest {
	t.Helper()
	r, _ := capacityFixture()
	raw, _ := json.Marshal(r)
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["tool_name_policy"] = "codex-function-names-v1"
	raw, _ = json.Marshal(fields)
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCodexNativeToolNamePolicyWireAndDecode(t *testing.T) {
	r := toolNamePolicyRequest(t)
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(w.Body), `"name":"workspace_read"`) || strings.Contains(string(w.Body), `"name":"workspace.read"`) {
		t.Fatal("invalid native name on wire")
	}
	var p CodexSSEParser
	if err = p.Feed([]byte(strings.ReplaceAll(codecStream(), "workspace.read", "workspace_read"))); err != nil {
		t.Fatal(err)
	}
	out, err := p.Finish(r)
	if err != nil || out.Result.Content[1].Call.Name != "workspace.read" {
		t.Fatal("canonical authority not restored", err)
	}
	raw, _ := json.Marshal(out.Mappings)
	if !strings.Contains(string(raw), `"native_name":"workspace_read"`) {
		t.Fatal("native name evidence lost")
	}
}

func TestCodexNativeToolNamesHistoryAndLegacy(t *testing.T) {
	r, mappings := codexMappingHistory()
	legacy, err := EncodeCodexInvocation(r, mappings, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Scope.Protocol, r.CapabilityRevision = CodexProductionRevision, CodexProductionRevision
	r.Effort, r.ContextPolicy, r.ToolNamePolicy = "low", CodexEstimatedContextPolicy, CodexToolNamePolicy
	for i := range mappings {
		mappings[i].NativeName = "workspace_read"
	}
	w, err := EncodeCodexInvocation(r, mappings, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(w.Body), `"name":"workspace.read"`) || !strings.Contains(string(legacy.Body), `"name":"workspace.read"`) {
		t.Fatal("history/legacy name policy")
	}
	if w.CommonDigest == legacy.CommonDigest || mappings[0].StudioCall != "a" || r.Content[1].Call.Name != "workspace.read" {
		t.Fatal("canonical identity changed")
	}
	mappings[0].NativeName = "other"
	if _, err = EncodeCodexInvocation(r, mappings, nil); err == nil {
		t.Fatal("foreign native name accepted")
	}
}

func TestCodexNativeToolNamesRejectCollisionAndUnknown(t *testing.T) {
	r := toolNamePolicyRequest(t)
	for _, name := range []string{"workspace_read", "workspace.read", "other"} {
		var p CodexSSEParser
		if err := p.Feed([]byte(strings.ReplaceAll(codecStream(), "workspace.read", name))); err != nil {
			t.Fatal(err)
		}
		_, err := p.Finish(r)
		if (err == nil) != (name == "workspace_read") {
			t.Fatal("unexpected native authority", name, err)
		}
	}
	r.Tools = append(r.Tools, InvocationToolDefinition{Name: "workspace_read", Schema: r.Tools[0].Schema})
	if _, err := EncodeCodexInvocation(r, nil, nil); err == nil {
		t.Fatal("colliding canonical names accepted")
	}
	r.Tools = r.Tools[:1]
	r.Tools[0].Name = strings.Repeat("x", 65)
	if _, err := EncodeCodexInvocation(r, nil, nil); err == nil {
		t.Fatal("oversize native name accepted")
	}
}

func TestCodexNativeNameResultMappingRejectsContradiction(t *testing.T) {
	r := toolNamePolicyRequest(t)
	var p CodexSSEParser
	if err := p.Feed([]byte(strings.ReplaceAll(codecStream(), "workspace.read", "workspace_read"))); err != nil {
		t.Fatal(err)
	}
	out, err := p.Finish(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, native := range []string{"", "workspace.read", "other"} {
		mappings := append([]NativeCallMapping(nil), out.Mappings...)
		mappings[0].NativeName = native
		if err := ValidateNativeCallMappings(r, out.Result, mappings); err == nil {
			t.Errorf("contradictory native name accepted before Tool consumption: %q", native)
		}
	}
}
