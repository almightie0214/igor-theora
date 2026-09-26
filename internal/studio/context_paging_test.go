package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestContextPagingPolicyRequiresComparableCatalogEvidence(t *testing.T) {
	r := codecRequest()
	r.Scope.Provider, r.Scope.Protocol = "openai", CodexProtocol
	window, high := int64(128000), int64(96000)
	model := CatalogModel{Context: &CatalogContext{Window: &window, AutoCompact: &high}}
	wire, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = contextPagingPolicy(r, wire, model); !errors.Is(err, ErrUnavailable) {
		t.Fatal("opaque catalog accounting enabled paging", err)
	}
	model.Context.AutoCompactUnit = "tokens"
	model.Context.AutoCompactInclusion = contextPagingFinalEnvelope
	policy, err := contextPagingPolicy(r, wire, model)
	if err != nil || policy.HighWater != int(high) || policy.LowWater != int(high-12000) || policy.SafeInputLimit != 112000 {
		t.Fatalf("policy: %+v %v", policy, err)
	}
	r.Private = []InvocationPrivateRef{{Scope: r.Scope, Reference: "opaque"}}
	if _, err = contextPagingPolicy(r, wire, model); !errors.Is(err, ErrUnavailable) {
		t.Fatal("opaque private continuation enabled paging", err)
	}
}

func TestContextPagingPlannerRetiresOnlyOldestCompletePrefix(t *testing.T) {
	content := []InvocationContent{
		{ID: "protected-context-0", Kind: "text", Role: "user", Text: "contract"},
		{ID: "a/item/0", Kind: "text", Role: "assistant", Text: "working"},
		pagingCall("a1", "a"), pagingCall("a2", "a"), pagingResult("a1", "a", ToolSucceeded), pagingResult("a2", "a", ToolSucceeded),
		pagingCall("b1", "b"), pagingResult("b1", "b", ToolEffectUnknown),
		pagingCall("c1", "c"), pagingResult("c1", "c", ToolSucceeded),
		pagingCall("d1", "d"), pagingResult("d1", "d", ToolSucceeded),
	}
	groups := contextPagingGroups(content, nil)
	if len(groups) != 4 || !groups[0].Complete || groups[1].Complete || !groups[2].Complete || !groups[3].Protected {
		t.Fatalf("groups: %+v", groups)
	}
	retired := retireableContextPrefix(groups)
	if len(retired) != 1 || retired[0].Identity != "a" {
		t.Fatalf("retired unsafe prefix: %+v", retired)
	}
}

func TestContextPagingPinsPendingAndNewestCompletedGroups(t *testing.T) {
	work := newInitialActiveWork()
	work.State.Pins = []ActiveWorkPin{{ID: "pin", Value: "a", Revision: "1111111111111111111111111111111111111111111111111111111111111111"}}
	work.State.PendingInput = []ActiveWorkEntry{{ID: "pending", Value: "b"}}
	content := []InvocationContent{
		{ID: "a", Kind: "text", Role: "assistant", Text: "old"},
		{ID: "b", Kind: "text", Role: "user", Text: "pending"},
		{ID: "c", Kind: "text", Role: "assistant", Text: "newest"},
	}
	groups := contextPagingGroups(content, &work)
	if !groups[0].Protected || !groups[1].Protected || !groups[2].Protected || len(retireableContextPrefix(groups)) != 0 {
		t.Fatalf("protected groups: %+v", groups)
	}
}

func TestContextPagingProtectsRequiredSourceGroup(t *testing.T) {
	work := newInitialActiveWork()
	work.State.RequiredSources = []ActiveWorkSourceEntry{{
		ID:    "evidence",
		Value: ActiveWorkSource{OriginRun: "run", Invocation: "required-invocation", Call: "required-call", Receipt: "receipt", OutputDigest: strings.Repeat("1", 64), OriginalSize: 2},
	}}
	content := []InvocationContent{
		pagingCall("required-call", "required-invocation"), pagingResult("required-call", "required-invocation", ToolSucceeded),
		pagingCall("latest-call", "latest-invocation"), pagingResult("latest-call", "latest-invocation", ToolSucceeded),
	}
	groups := contextPagingGroups(content, &work)
	if len(groups) != 2 || !groups[0].Protected || !groups[1].Protected || len(retireableContextPrefix(groups)) != 0 {
		t.Fatal("required source group became retireable", groups)
	}
}

func TestContextPagingArchiveExcludesTemporaryGrant(t *testing.T) {
	store, manifest, call := temporaryStudioFixture(t)
	secret := "archive-secret-grant"
	store.BindTemporaryTools(TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: secret, Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, grant string, apply func() error) error {
			if grant != secret {
				return ErrConflict
			}
			return apply()
		},
	})
	result, err := store.DispatchTool(t.Context(), call)
	if err != nil {
		t.Fatal(err)
	}
	native := InvocationToolCall{ID: call.ID, Invocation: call.Invocation, Name: call.Tool, Arguments: json.RawMessage(`{"tool":"workspace.patch","reason":"edit","impact":"workspace"}`)}
	visible := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: result.Status, Output: string(result.Output), Source: call.ID, EffectReceipt: "temporary/receipt", Size: uint64(result.Size)}
	archive, _, err := canonicalContextContent([]InvocationContent{{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &native}, {ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &visible}})
	if err != nil || bytes.Contains(archive, []byte(secret)) {
		t.Fatal("portable archive exposed temporary Tool grant", manifest.ID, err, string(archive))
	}
}

func TestContextPagingPublishesArchiveAndExactReadAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "paging.sqlite")
	db, store := openJournal(t, path)
	manifest := admitSourceTools(t, store, "paging", []string{"source.read"})
	head, policy := contextPagingHead(t, store, manifest)
	candidate, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, nil)
	if err != nil || candidate.archive == nil {
		t.Fatal("candidate", err)
	}
	published, err := store.publishContextPaging(t.Context(), candidate)
	if err != nil || published.PagingGeneration != 1 || published.ArchiveHead == "" || published.Previous != head.ID {
		t.Fatalf("publish: %+v %v", published, err)
	}
	archive := *candidate.archive
	assertContextArchiveRead(t, store, manifest, archive)
	assertContextPagingReopen(t, db, path, manifest, published)
}

func assertContextArchiveRead(t *testing.T, store *Store, manifest RunManifest, archive ContextArchiveManifest) {
	t.Helper()
	head, err := store.ContextHead(t.Context(), manifest.Admission.Lane, manifest.ID)
	if err != nil || head.Invocation == nil {
		t.Fatal("archive projection head missing", err)
	}
	item := archiveProjectionItem(*head.Invocation)
	var envelope struct {
		Archives contextArchiveProjection `json:"context_archives"`
	}
	if item == nil || json.Unmarshal([]byte(item.Text), &envelope) != nil || len(envelope.Archives.Items) == 0 || envelope.Archives.Items[len(envelope.Archives.Items)-1].Source != archive.Source {
		t.Fatal("model-visible archive locator missing", item)
	}
	locator := envelope.Archives.Items[len(envelope.Archives.Items)-1]
	opened, err := store.toolSource(t.Context(), ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "read", ID: "read", Tool: "source.read", Source: locator.Source, Limit: locator.Bytes})
	if err != nil || sha256.Sum256(opened) != archive.Digest || strings.Contains(string(opened), "private-contract") || !strings.Contains(string(opened), "old-a") {
		t.Fatalf("archive read: %q %v", opened, err)
	}
	if _, err = store.toolSource(t.Context(), ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "bad-range", ID: "bad-range", Tool: "source.read", Source: archive.Source, Offset: archive.Bytes, Limit: 1}); err == nil {
		t.Fatal("out-of-range archive read accepted")
	}
	changed := archive
	changed.Digest[0]++
	if validContextArchiveManifest(changed) {
		t.Fatal("tampered archive remained valid")
	}
	reviewer := manifest
	reviewer.Admission.Review = new(ReviewerPacket)
	if _, err = store.reopenContextArchive(t.Context(), reviewer, archive.Source, 0, 1); err == nil {
		t.Fatal("reviewer widened archive authority")
	}
	assertContextArchiveScope(t, store, manifest, archive)
}

func assertContextArchiveScope(t *testing.T, store *Store, manifest RunManifest, archive ContextArchiveManifest) {
	t.Helper()
	wrongLane := manifest
	wrongLane.Admission.Lane.Agent = "foreign"
	if _, err := store.reopenContextArchive(t.Context(), wrongLane, archive.Source, 0, 1); err == nil {
		t.Fatal("wrong lane opened archive")
	}
	wrongProject := manifest
	wrongProject.Admission.Lane.Room.Project = "foreign"
	if _, err := store.reopenContextArchive(t.Context(), wrongProject, archive.Source, 0, 1); err == nil {
		t.Fatal("wrong project opened archive")
	}
	wrongRun := manifest
	wrongRun.ID = "foreign"
	if _, err := store.reopenContextArchive(t.Context(), wrongRun, archive.Source, 0, 1); err == nil {
		t.Fatal("wrong run opened archive")
	}
}

func assertContextPagingReopen(t *testing.T, db *sql.DB, path string, manifest RunManifest, published ContextView) {
	t.Helper()
	var archives, views int
	if err := db.QueryRow(`SELECT count(*) FROM studio_context_archives WHERE run_id=?`, manifest.ID).Scan(&archives); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM studio_context_views WHERE run_id=?`, manifest.ID).Scan(&views); err != nil || archives != 1 || views != 2 {
		t.Fatal("non-atomic archive/view publication", archives, views, err)
	}
	db.Close()
	_, reopened := openJournal(t, path)
	recovered, err := reopened.ContextHead(context.Background(), manifest.Admission.Lane, manifest.ID)
	if err != nil || recovered.ID != published.ID || recovered.PagingGeneration != 1 || recovered.ArchiveHead != published.ArchiveHead {
		t.Fatal("committed paging generation not recovered", recovered.ID, err)
	}
}

func TestContextPagingRejectsStaleHeadAndEffectFence(t *testing.T) {
	t.Run("head", func(t *testing.T) {
		_, store := openJournal(t, filepath.Join(t.TempDir(), "head.sqlite"))
		manifest := admitSourceTools(t, store, "head", []string{"source.read"})
		head, policy := contextPagingHead(t, store, manifest)
		candidate, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, nil)
		if err != nil {
			t.Fatal(err)
		}
		winner := head
		winner.ID, winner.Previous = "", head.ID
		if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
			if err := saveContextView(t.Context(), tx, &winner); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, winner.ID, head.Run)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err = store.publishContextPaging(t.Context(), candidate); !errors.Is(err, ErrConflict) {
			t.Fatal("stale head published", err)
		}
	})
	t.Run("effect", func(t *testing.T) {
		_, store := openJournal(t, filepath.Join(t.TempDir(), "effect.sqlite"))
		manifest := admitSourceTools(t, store, "effect", []string{"source.read"})
		head, policy := contextPagingHead(t, store, manifest)
		candidate, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, nil)
		if err != nil {
			t.Fatal(err)
		}
		result := ToolResult{Run: manifest.ID, Invocation: "late", Call: "late", Status: ToolEffectUnknown}
		raw, _ := json.Marshal(result)
		digest := sha256.Sum256([]byte("late"))
		if _, err = store.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, manifest.ID, "late", digest[:], raw, []byte{}); err != nil {
			t.Fatal(err)
		}
		if _, err = store.publishContextPaging(t.Context(), candidate); !errors.Is(err, ErrConflict) {
			t.Fatal("stale effect fence published", err)
		}
		effects, err := store.materialCapacityEffects(t.Context(), ContextCommand{Lane: manifest.Admission.Lane, Run: manifest.ID})
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, effects)
		if err != nil {
			t.Fatal(err)
		}
		parked, err := store.publishContextPaging(t.Context(), fresh)
		if err != nil || parked.State != "parked" || parked.Reason != string(EffectUnknown) || parked.PagingGeneration != 1 {
			t.Fatal("unknown effect was not preserved across paging", parked.State, parked.Reason, err)
		}
	})
}

func TestContextPagingNoProgressIsStable(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "no-progress.sqlite"))
	manifest := admitSourceTools(t, store, "no-progress", []string{"source.read"})
	head, policy := contextPagingHead(t, store, manifest)
	head.Invocation.Content = []InvocationContent{{ID: "protected-context-only", Kind: "text", Role: "user", Text: strings.Repeat("x", 100)}}
	wire, err := EncodeCodexInvocation(*head.Invocation, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	head.EnvelopeDigest, head.CommonDigest, head.Observation.EnvelopeBytes = wire.WireDigest, &wire.CommonDigest, len(wire.Body)
	head.ID, head.Previous = "", head.ID
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &head); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, head.ID, head.Run)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	policy.CurrentEstimate, policy.HighWater = estimateCodexInput(*head.Invocation, wire), 1
	candidate, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, nil)
	if err != nil || candidate.archive != nil || candidate.next.PagingAttempt == nil {
		t.Fatal("no-progress candidate", err)
	}
	first, err := store.publishContextPaging(t.Context(), candidate)
	if err != nil || first.State != "parked" || first.PagingGeneration != 0 {
		t.Fatal("no-progress publish", err)
	}
	var archives int
	if err = store.db.QueryRow(`SELECT count(*) FROM studio_context_archives WHERE run_id=?`, manifest.ID).Scan(&archives); err != nil || archives != 0 {
		t.Fatal("no-progress archived content", archives, err)
	}
	assertRepeatedPagingNoProgress(t, store, manifest, first, policy)
}

func TestContextPagingInsufficientShrinkDoesNotPublishGeneration(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "insufficient-shrink.sqlite"))
	manifest := admitSourceTools(t, store, "insufficient-shrink", []string{"source.read"})
	head, policy := contextPagingHead(t, store, manifest)
	head.Observation.EnvelopeBytes = 1
	candidate, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, nil)
	if err != nil || candidate.archive != nil || candidate.next.PagingGeneration != head.PagingGeneration || candidate.next.PagingAttempt == nil || candidate.next.PagingAttempt.Status != "insufficient_shrink" {
		t.Fatal("insufficient shrink did not produce a stable no-progress candidate", candidate.next, err)
	}
}

func assertRepeatedPagingNoProgress(t *testing.T, store *Store, manifest RunManifest, first ContextView, policy ContextPagingPolicy) {
	t.Helper()
	views := 0
	if err := store.db.QueryRow(`SELECT count(*) FROM studio_context_views WHERE run_id=?`, manifest.ID).Scan(&views); err != nil {
		t.Fatal(err)
	}
	repeated, err := buildContextPagingCandidate(manifest.Admission.Lane, first, policy, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := store.publishContextPaging(t.Context(), repeated)
	var after int
	if scanErr := store.db.QueryRow(`SELECT count(*) FROM studio_context_views WHERE run_id=?`, manifest.ID).Scan(&after); err != nil || scanErr != nil || again.ID != first.ID || after != views {
		t.Fatal("identical no-progress attempt republished", after, views, err, scanErr)
	}
}

func TestContextPagingLowWaterMissAndRepeatedGeneration(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "generation.sqlite"))
	manifest := admitSourceTools(t, store, "generation", []string{"source.read"})
	head, policy := contextPagingHead(t, store, manifest)
	firstCandidate, err := buildContextPagingCandidate(manifest.Admission.Lane, head, policy, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.publishContextPaging(t.Context(), firstCandidate)
	if err != nil || first.PagingGeneration != 1 {
		t.Fatal("first generation", err)
	}
	ordinary := first
	ordinary.ID, ordinary.Previous = "", first.ID
	ordinary.Invocation = new(InvocationRequest)
	*ordinary.Invocation = *first.Invocation
	ordinary.Invocation.Content = append(slices.Clone(first.Invocation.Content), InvocationContent{ID: "latest", Kind: "text", Role: "assistant", Text: strings.Repeat("latest", 100)})
	wire, err := EncodeCodexInvocation(*ordinary.Invocation, ordinary.Mappings, nil)
	if err != nil {
		t.Fatal(err)
	}
	ordinary.EnvelopeDigest, ordinary.CommonDigest = wire.WireDigest, &wire.CommonDigest
	ordinary.Observation.EnvelopeBytes, ordinary.Observation.EstimatedInputTokens = len(wire.Body), estimateCodexInput(*ordinary.Invocation, wire)
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &ordinary); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, ordinary.ID, ordinary.Run, first.ID)
		return err
	}); err != nil || ordinary.PagingGeneration != 1 {
		t.Fatal("ordinary successor changed generation", err)
	}
	policy.CurrentEstimate, policy.HighWater, policy.LowWater = ordinary.Observation.EstimatedInputTokens, ordinary.Observation.EstimatedInputTokens, 1
	secondCandidate, err := buildContextPagingCandidate(manifest.Admission.Lane, ordinary, policy, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.publishContextPaging(t.Context(), secondCandidate)
	if err != nil || second.PagingGeneration != 2 || second.ArchiveHead == first.ArchiveHead || second.Reason != "low_water_target_unmet" {
		t.Fatalf("second generation: %+v %v", second, err)
	}
}

func TestContextPagingUsesAdmittedCatalogPolicy(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "catalog.sqlite"))
	selection, _ := selectionFixture(t, store, true)
	manifest, err := store.Manifest(t.Context(), selection.Lane, selection.Run)
	if err != nil {
		t.Fatal(err)
	}
	request := contextInvocationFixture(t, store, selection, "old")
	request.Content = []InvocationContent{
		{ID: "old", Kind: "text", Role: "assistant", Text: strings.Repeat("old", 1000)},
		{ID: "new", Kind: "text", Role: "assistant", Text: "new"},
	}
	wire, err := EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var catalog CatalogObservation
	if err = store.readObservation(t.Context(), "catalog", request.RouteRevision, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Revision = "paging-catalog"
	high := int64(estimateCodexInput(request, wire))
	catalog.Models[0].Context.AutoCompact = &high
	catalog.Models[0].Context.AutoCompactUnit = "tokens"
	catalog.Models[0].Context.AutoCompactInclusion = contextPagingFinalEnvelope
	if err = store.recordCatalog(t.Context(), catalog); err != nil {
		t.Fatal(err)
	}
	request.RouteRevision = catalog.Revision
	wire, err = EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	work := newInitialActiveWork()
	head := ContextView{Run: manifest.ID, ManifestDigest: manifest.Digest, Checkpoint: "checkpoint", RemainingWork: "work", State: "ready", Resumable: true, Invocation: &request, CommonDigest: &wire.CommonDigest, EnvelopeDigest: wire.WireDigest, Observation: ContextObservation{EnvelopeBytes: len(wire.Body), EstimatedInputTokens: estimateCodexInput(request, wire)}, ActiveWork: &work}
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &head); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?)`, manifest.ID, head.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	paged, err := store.PageContext(t.Context(), selection.Lane, selection.Run)
	if err != nil || paged.PagingGeneration != 1 || len(paged.Invocation.Content) != 2 || archiveProjectionItem(*paged.Invocation) == nil {
		t.Fatalf("catalog paging: %+v %v", paged, err)
	}
}

func contextPagingHead(t *testing.T, store *Store, manifest RunManifest) (ContextView, ContextPagingPolicy) {
	t.Helper()
	request := codecRequest()
	request.Scope.Principal = "principal"
	request.Content = []InvocationContent{
		{ID: "protected-context-0", Kind: "text", Role: "user", Text: "private-contract"},
		{ID: "old-a", Kind: "text", Role: "assistant", Text: strings.Repeat("old-a", 100)},
		{ID: "old-b", Kind: "text", Role: "assistant", Text: strings.Repeat("old-b", 100)},
		{ID: "newest", Kind: "text", Role: "assistant", Text: strings.Repeat("newest", 1000)},
	}
	wire, err := EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	work := newInitialActiveWork()
	head := ContextView{Run: manifest.ID, ManifestDigest: manifest.Digest, Checkpoint: "checkpoint", RemainingWork: "work", State: "ready", Resumable: true, Invocation: &request, CommonDigest: &wire.CommonDigest, EnvelopeDigest: wire.WireDigest, Observation: ContextObservation{EnvelopeBytes: len(wire.Body), EstimatedInputTokens: estimateCodexInput(request, wire)}, ActiveWork: &work}
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &head); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?)`, manifest.ID, head.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	estimate := estimateCodexInput(request, wire)
	return head, ContextPagingPolicy{Revision: strings.Repeat("a", 64), SafeInputLimit: estimate + 1000, HighWater: estimate, LowWater: 1, CurrentEstimate: estimate}
}

func pagingCall(id, invocation string) InvocationContent {
	return InvocationContent{ID: id, Kind: "tool_call", Role: "assistant", Call: &InvocationToolCall{ID: id, Invocation: invocation, Name: "workspace.read", Arguments: []byte(`{"path":"x"}`)}}
}

func pagingResult(call, invocation string, status ToolStatus) InvocationContent {
	return InvocationContent{ID: call + "-result", Kind: "tool_result", Role: "tool", Result: &InvocationToolResult{Call: call, Invocation: invocation, Status: status, Output: "ok", Source: call, EffectReceipt: "receipt-" + call}}
}
