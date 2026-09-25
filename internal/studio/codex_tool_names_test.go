package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCodexNativeToolNamePolicyWireAndDecode(t *testing.T) {
	r := codecRequest()
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(w.Body), `"name":"workspace_read"`) || strings.Contains(string(w.Body), `"name":"workspace.read"`) {
		t.Fatal("invalid native name on wire")
	}
	var p CodexSSEParser
	if err = p.Start(r, nil); err != nil {
		t.Fatal(err)
	}
	if err = p.Feed([]byte(strings.ReplaceAll(codecStream(), "workspace.read", "workspace_read"))); err != nil {
		t.Fatal(err)
	}
	out, err := p.Finish()
	if err != nil || out.Result.Content[1].Call.Name != "workspace.read" {
		t.Fatal("canonical authority not restored", err)
	}
	raw, _ := json.Marshal(out.Mappings)
	if !strings.Contains(string(raw), `"native_name":"workspace_read"`) {
		t.Fatal("native name evidence lost")
	}
}

func TestCodexNativeToolNamesHistory(t *testing.T) {
	r, mappings := codexMappingHistory()
	w, err := EncodeCodexInvocation(r, mappings, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(w.Body), `"name":"workspace.read"`) || mappings[0].StudioCall != "a" || r.Content[1].Call.Name != "workspace.read" {
		t.Fatal("canonical/native authority changed")
	}
	mappings[0].NativeName = "other"
	if _, err = EncodeCodexInvocation(r, mappings, nil); err == nil {
		t.Fatal("foreign native name accepted")
	}
}

func TestCodexNativeToolNamesRejectCollisionAndUnknown(t *testing.T) {
	r := codecRequest()
	for _, name := range []string{"workspace_read", "workspace.read", "other"} {
		var p CodexSSEParser
		if err := p.Start(r, nil); err != nil {
			t.Fatal(err)
		}
		if err := p.Feed([]byte(strings.ReplaceAll(codecStream(), "workspace_read", name))); err != nil {
			t.Fatal(err)
		}
		out, err := p.Finish()
		if err != nil {
			t.Fatal(name, err)
		}
		if name == "workspace_read" {
			continue
		}
		if name == "other" {
			if out.Result.Content[1].Call.Name != "other" {
				t.Fatal(out.Result.Content[1].Call.Name)
			}
			continue
		}
		if ValidateNativeCallMappings(r, out.Result, out.Mappings) == nil {
			t.Fatal("contradictory native name accepted")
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
	r := codecRequest()
	var p CodexSSEParser
	if err := p.Start(r, nil); err != nil {
		t.Fatal(err)
	}
	if err := p.Feed([]byte(strings.ReplaceAll(codecStream(), "workspace.read", "workspace_read"))); err != nil {
		t.Fatal(err)
	}
	out, err := p.Finish()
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
