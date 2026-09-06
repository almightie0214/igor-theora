package studio

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestCodexProfilePinned(t *testing.T) {
	for _, key := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "OPENAI_BASE_URL", "CODEX_HOME"} {
		t.Setenv(key, "https://untrusted.invalid")
	}
	data, err := os.ReadFile("testdata/codex-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	var want CodexSupportProfile
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	got := CodexProfile()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("profile differs from reviewed fixture: %#v", got)
	}
	got.Scopes[0] = "untrusted"
	got.Headers["Authorization"] = "untrusted"
	got.Features["native_tools"] = ProfileSupported
	if !reflect.DeepEqual(CodexProfile(), want) {
		t.Fatal("caller mutated profile authority")
	}
}

func TestCodexProfileUnavailable(t *testing.T) {
	for _, feature := range []string{"native_tools", "output_bound", "actual_cost", "unknown", "text"} {
		t.Run(feature, func(t *testing.T) {
			if err := AdmitCodexProfile(CodexProfileRevision, []string{feature}); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("unimplemented OAuth route admitted: %v", err)
			}
		})
	}
	if err := AdmitCodexProfile("foreign-revision", nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := AdmitCodexProfile(CodexProfileRevision, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("empty requirements activated route")
	}
	if _, err := ResolveModel("codex", "gpt-4.1-2025-04-14", nil); err == nil {
		t.Fatal("API-key catalog leaked into OAuth")
	}
}
