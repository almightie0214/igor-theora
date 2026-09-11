package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAutomaticAdmissionCapturesDefaultBeforeAccounts(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "default.sqlite"))
	c := manifestFixture(t, s)
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	route := material["Route"].(map[string]any)
	route["Provider"], route["Protocol"], route["FixedAccount"], route["ApprovedPool"], route["CatalogRevisions"] = "openai", CodexProtocol, "", nil, nil
	raw, _ := json.Marshal(material)
	captured, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	c.Crew = captured
	first, err := s.Admit(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if first.Admission.SelectionPolicy.Source != "system_default" || first.Admission.SelectionPolicy.Revision != 0 {
		t.Fatal(first.Admission.SelectionPolicy)
	}
	if _, err := s.PublishRotation(context.Background(), PolicyCaller{"operator", true}, RotationCommand{Command: "global", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	replay, err := s.Admit(context.Background(), c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal("re-resolved admission", err)
	}
	c.Origin.NodeRun.RunID += "-new"
	next, err := s.Admit(context.Background(), c)
	if err != nil || next.Admission.SelectionPolicy.Source != "user" || next.Admission.SelectionPolicy.Mode != RotationSequential {
		t.Fatal("new policy not captured", err)
	}
}
func TestEvidenceKindExtensionDoesNotChangeDDL(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "evidence.sqlite"))
	c := manifestFixture(t, s)
	m, err := s.Admit(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	event := EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: "future", Kind: "new_internal_diagnostic", Invocation: "inv", Reference: "safe_reason", Digest: sha256.Sum256([]byte("facts"))}
	first, err := s.appendEvidence(context.Background(), event)
	if err != nil {
		t.Fatal(err)
	}
	same, err := s.appendEvidence(context.Background(), event)
	if err != nil || same.Sequence != first.Sequence {
		t.Fatal("replay", err)
	}
	event.Reference = "different"
	if _, err := s.appendEvidence(context.Background(), event); !errors.Is(err, ErrConflict) {
		t.Fatal("overwrite accepted", err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := reopened.QueryEvidence(context.Background(), c.Lane, m.ID, 0, 10)
	if err != nil || len(events) != 1 || events[0].Kind != "new_internal_diagnostic" || events[0].Sequence != first.Sequence {
		t.Fatal("new kind reopen", events, err)
	}
	for _, kind := range []EvidenceKind{"", "Upper", "a-b", "a\x00", EvidenceKind(strings.Repeat("a", 65)), "한글"} {
		event.Kind, event.Command = kind, "invalid"
		if _, err := s.appendEvidence(context.Background(), event); err == nil {
			t.Fatal("invalid kind", kind)
		}
	}
}
func TestQuotaWindowRecoveryRequiresEvidence(t *testing.T) {
	now := time.Now()
	full, spare := 100.0, 12.0
	exhausted := QuotaObservation{ObservedAt: now.Add(-time.Minute), Windows: []QuotaWindow{{Name: "primary", UsedPercent: &full}}}
	if quotaWindowsAvailable([]QuotaObservation{exhausted}, now) {
		t.Fatal("unknown reset became available")
	}
	unknown := QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{{Name: "primary"}}}
	if quotaWindowsAvailable([]QuotaObservation{exhausted, unknown}, now) {
		t.Fatal("unknown cleared limit")
	}
	exhausted.Windows[0].ResetAt = now.Add(time.Minute)
	if quotaWindowsAvailable([]QuotaObservation{exhausted}, now) {
		t.Fatal("early reset")
	}
	if !quotaWindowsAvailable([]QuotaObservation{exhausted}, now.Add(2*time.Minute)) {
		t.Fatal("verified reset ignored")
	}
	recovered := QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{{Name: "primary", UsedPercent: &spare}}}
	if !quotaWindowsAvailable([]QuotaObservation{recovered, exhausted}, now) {
		t.Fatal("older observation replaced recovery")
	}
}
