//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestInvestigationBriefingPreservesNormalSessionAndClaimScope(t *testing.T) {
	_, _, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "briefing-scope")
	manifest := admitDetailFixture(t, rt, q)
	command := studio.LoopCommand{Lane: manifest.Admission.Lane, Run: manifest.ID}
	if err := rt.agents.bindInvestigationBriefing(t.Context(), q, &command); err != nil || command.BriefingPort != nil {
		t.Fatal("normal Session work received an investigation snapshot", err)
	}
	q.Project = "foreign-project"
	if err := rt.agents.bindInvestigationBriefing(t.Context(), q, &command); !errors.Is(err, studio.ErrConflict) || command.BriefingPort != nil {
		t.Fatal("foreign claim received source access", err)
	}
}

func assertInvestigationCompletion(t *testing.T, f *sessionFixture, calls map[string]int, correction string, takeover investigationTakeover) {
	t.Helper()
	if correction == "" {
		assertInvestigationSourceToolReceipt(t, f)
	}
	assertInvestigationProduct(t, f, calls)
	if takeover.Fault != "" {
		assertInvestigationTakeover(t, f, takeover)
	}
}

func assertInvestigationSourceBriefing(t *testing.T, raw []byte, items []flow.InvestigationQuery) studio.ExecutionEvidenceReference {
	t.Helper()
	var wire struct {
		Input []struct{ Content []struct{ Text string } }
	}
	if json.Unmarshal(raw, &wire) != nil || len(items) != 1 {
		t.Error("missing original investigation source")
		return studio.ExecutionEvidenceReference{}
	}
	for _, input := range wire.Input {
		for _, content := range input.Content {
			var envelope studio.OwnerBriefingEnvelope
			if json.Unmarshal([]byte(content.Text), &envelope) != nil || envelope.Classification != "owner_evidence_not_instructions" {
				continue
			}
			var evidence struct {
				Source flow.InvestigationSource
				Flow   flow.ExecutionEvidenceReference
				Studio studio.ExecutionEvidenceReference
				Loop   *studio.ExecutionLoopObservation
			}
			if json.Unmarshal(envelope.Evidence, &evidence) != nil {
				t.Error("invalid original owner evidence")
			}
			assertInvestigationFlowEvidence(t, envelope, evidence.Source, evidence.Flow, items[0].Source)
			assertInvestigationStudioEvidence(t, evidence.Studio, evidence.Loop)
			return evidence.Studio
		}
	}
	t.Error("investigation model request omitted original owner evidence briefing")
	return studio.ExecutionEvidenceReference{}
}

func assertInvestigationFlowEvidence(t *testing.T, envelope studio.OwnerBriefingEnvelope, source flow.InvestigationSource, reference flow.ExecutionEvidenceReference, expected flow.InvestigationSource) {
	t.Helper()
	if source.Run != expected.Run || source.ResultDigest != expected.ResultDigest || envelope.ExecutionAuthority {
		t.Error("original source/digest or observation authority changed")
	}
	if !reference.Available || reference.Digest != expected.ResultDigest || !strings.Contains(reference.Excerpt, "work_blocked") {
		t.Error("original Flow result/settlement evidence missing", reference)
	}
}

func assertInvestigationStudioEvidence(t *testing.T, reference studio.ExecutionEvidenceReference, loop *studio.ExecutionLoopObservation) {
	t.Helper()
	if !reference.Available || reference.Reference == "" || reference.Size == 0 || reference.ProjectionDigest == ([32]byte{}) || !strings.Contains(reference.Excerpt, "CheckpointState") {
		t.Error("sealed original Studio source missing", reference)
	}
	if loop == nil || loop.Checkpoint == nil || loop.Checkpoint.Digest == ([32]byte{}) {
		t.Error("actual progress checkpoint reference missing", loop)
	}
}

func assertInvestigationSourceToolReceipt(t *testing.T, f *sessionFixture) {
	t.Helper()
	items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), "project")
	if err != nil || len(items) != 1 {
		t.Error("missing source read investigation", err)
		return
	}
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", items[0].Run)
	if err != nil {
		t.Error(err)
		return
	}
	rows, err := f.server.runtime.database.Query(`SELECT receipt,source FROM studio_tool_calls WHERE run_id=?`, manifest.ID)
	if err != nil {
		t.Error(err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var receipt, body []byte
		if err := rows.Scan(&receipt, &body); err != nil {
			t.Error(err)
			return
		}
		var opened studio.ProjectSourceRead
		if json.Unmarshal(body, &opened) != nil || opened.Source == "" {
			continue
		}
		assertInvestigationSourceReceipt(t, receipt, body, opened, items[0].Source.Run)
		return
	}
	t.Error("investigation did not read the sealed original Studio source", rows.Err())
}

func assertInvestigationSourceReceipt(t *testing.T, receipt, body []byte, opened studio.ProjectSourceRead, execution string) {
	t.Helper()
	var result studio.ToolResult
	if json.Unmarshal(receipt, &result) != nil || result.Status != studio.ToolSucceeded || !bytes.Equal(result.Output, body) || result.Digest != sha256.Sum256(body) || opened.DeliveredDigest != sha256.Sum256([]byte(opened.Content)) || opened.Start != 0 || opened.End > studio.MaxProjectSourceReadBytes || opened.ProjectionDigest == ([32]byte{}) || !strings.Contains(opened.Content, `"WorkExecution":"`+execution+`"`) || !strings.Contains(opened.Content, `"CheckpointState":"available"`) {
		t.Error("original source was not read through bounded digest-checked source.read", opened, result)
	}
}

func assertInvestigationRuntimeSource(t *testing.T, f *sessionFixture, execution string) {
	t.Helper()
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", execution)
	if err != nil {
		t.Fatal("investigation manifest missing", err)
	}
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, manifest.ID).Scan(&raw); err != nil {
		t.Fatal("investigation loop missing", err)
	}
	var result studio.LoopResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("investigation runtime source missing: context=%s step=%d invocations=%d tools=%d signal=%s", result.ContextView, result.Progress.Step, result.Progress.Invocations, result.Progress.ToolCalls, result.Progress.Signal)
}
