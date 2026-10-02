package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestProjectSourceResolverAndContextSearchShareAuthorizedResults(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "historical.sqlite"))
	public := indexProjectSource(t, s, ProjectSourceCommand{
		Project: "p", Command: "publish-korean", Kind: "knowledge", Lineage: "lesson-retry",
		Revision: sha256.Sum256([]byte("r1")), Title: "재시도 경로", Metadata: map[string]string{"path": "internal/studio/store.go"},
		Projection: []byte(`{"lesson":"짧은 E42 오류는 store.go에서 재시도한다"}`), ProjectReadable: true, Available: true,
	})
	private := indexProjectSource(t, s, ProjectSourceCommand{
		Project: "p", Command: "private-canary", Kind: "work", Lineage: "private",
		Revision: sha256.Sum256([]byte("private")), Title: "private", Projection: []byte("E42 private canary"), Available: true,
	})
	indexProjectSource(t, s, ProjectSourceCommand{
		Project: "foreign", Command: "foreign-canary", Kind: "work", Lineage: "foreign",
		Revision: sha256.Sum256([]byte("foreign")), Title: "foreign", Projection: []byte("E42 foreign canary"), ProjectReadable: true, Available: true,
	})

	direct, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "E42 store.go 재시도", Limit: 8})
	if err != nil || direct.Degraded || len(direct.Hits) != 1 || direct.Hits[0].Source != public.Source {
		t.Fatalf("direct resolver: %+v %v", direct, err)
	}
	manifest := admitSourceTools(t, s, "p", []string{"context.search", "source.read"})
	call := ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "search", ID: "search", Tool: "context.search", Query: "E42 store.go 재시도", Limit: 8}
	result, err := s.DispatchTool(t.Context(), call)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatalf("context.search: %+v %v", result, err)
	}
	var fromTool ProjectSourceSearchResult
	if err = json.Unmarshal(result.Output, &fromTool); err != nil || !reflect.DeepEqual(direct, fromTool) {
		t.Fatalf("tool and resolver diverged: %+v %+v %v", direct, fromTool, err)
	}
	assertHiddenAndZeroProjectSources(t, s, manifest, private)
}

func assertHiddenAndZeroProjectSources(t *testing.T, s *Store, manifest RunManifest, private ProjectSourceReceipt) {
	t.Helper()
	readPrivate := ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "private", ID: "private", Tool: "source.read", Source: private.Source, Limit: 1}
	denied, err := s.DispatchTool(t.Context(), readPrivate)
	if err != nil || denied.Status != ToolFailed || denied.Error != ProjectSourceNotAvailable {
		t.Fatalf("private projection opened: %+v %v", denied, err)
	}
	zero, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "absent-token", Limit: 8})
	if err != nil || zero.Degraded || len(zero.Hits) != 0 {
		t.Fatalf("zero hit is not normal: %+v %v", zero, err)
	}
	if _, err = s.ProjectSource(t.Context(), ProjectSourceCommand{Project: "p", Command: "credential", Kind: "credential", Lineage: "secret", Revision: sha256.Sum256([]byte("secret")), Projection: []byte("token"), ProjectReadable: true, Available: true}); err == nil {
		t.Fatal("credential projection became Project-readable")
	}
}

func TestSharedJournalNeedsExplicitProjectProjection(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "journal-project.sqlite"))
	first := manifestFixture(t, s)
	if _, err := s.Append(t.Context(), AppendCommand{Lane: first.Lane, Command: "shared", Visibility: Shared, Body: "cross-room-canary"}); err != nil {
		t.Fatal(err)
	}
	otherRoom, err := s.CreateRoom(t.Context(), "p", "other-room")
	if err != nil {
		t.Fatal(err)
	}
	otherLane, err := s.CreateLane(t.Context(), otherRoom, first.Lane.Agent, first.Lane.RoleRevision, "other-lane")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.Query(t.Context(), JournalQuery{Lane: otherLane, Limit: 10})
	if err != nil || len(entries) != 0 {
		t.Fatalf("Room-scoped journal leaked: %+v %v", entries, err)
	}
	before, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "cross-room-canary", Limit: 8})
	if err != nil || len(before.Hits) != 0 {
		t.Fatalf("raw journal was implicitly indexed: %+v %v", before, err)
	}
	receipt := indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "publish-journal", Kind: "journal", Lineage: "journal/shared", Revision: sha256.Sum256([]byte("journal-r1")), Title: "shared note", Projection: []byte("cross-room-canary"), ProjectReadable: true, Available: true})
	after, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "cross-room-canary", Limit: 8})
	if err != nil || len(after.Hits) != 1 || after.Hits[0].Source != receipt.Source {
		t.Fatalf("explicit project projection missing: %+v %v", after, err)
	}
}

func TestOpaqueHistoricalSourceReadReauthorizesRevisionAndRange(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "opaque.sqlite"))
	body := []byte("한글-English/path E7")
	first := indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "publish-r1", Kind: "work", Lineage: "work/result", Revision: sha256.Sum256([]byte("r1")), Title: "result", Projection: body, ProjectReadable: true, Available: true})
	m := admitSourceTools(t, s, "p", []string{"source.read"})
	call := ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "read", ID: "read", Tool: "source.read", Source: first.Source, Offset: 0, Limit: len("한글")}
	assertHistoricalSourceRead(t, s, call, first, body)
	assertInvalidHistoricalRanges(t, s, call, len(body))
	second := indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "publish-r2", Kind: "work", Lineage: "work/result", Revision: sha256.Sum256([]byte("r2")), Title: "result", Projection: []byte("replacement"), ProjectReadable: true, Available: true})
	assertStaleHistoricalSource(t, s, call, first, second)
	indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "withdraw-r2", Kind: "work", Lineage: "work/result", Revision: second.Revision, Available: false})
	assertRevokedHistoricalSource(t, s, call, second)
	foreign := indexProjectSource(t, s, ProjectSourceCommand{Project: "foreign", Command: "foreign", Kind: "work", Lineage: "work/result", Revision: sha256.Sum256([]byte("foreign")), Projection: []byte("foreign"), ProjectReadable: true, Available: true})
	assertUnavailableHistoricalSources(t, s, call, foreign.Source)
}

func assertHistoricalSourceRead(t *testing.T, s *Store, call ToolCall, first ProjectSourceReceipt, body []byte) {
	t.Helper()
	result, err := s.DispatchTool(t.Context(), call)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatalf("historical read: %+v %v", result, err)
	}
	var opened ProjectSourceRead
	if err = json.Unmarshal(result.Output, &opened); err != nil || opened.Source != first.Source || opened.Start != 0 || opened.End != len("한글") || opened.Unit != ProjectSourceByteUnit || opened.ProjectionDigest != sha256.Sum256(body) || opened.DeliveredDigest != sha256.Sum256([]byte("한글")) || opened.Content != "한글" {
		t.Fatalf("bad source envelope: %+v %v", opened, err)
	}
}

func assertInvalidHistoricalRanges(t *testing.T, s *Store, call ToolCall, size int) {
	t.Helper()
	for id, bounds := range map[string][2]int{"split-rune": {1, 2}, "overflow": {size - 1, 2}, "widen": {0, size + 1}} {
		call.ID, call.Offset, call.Limit = id, bounds[0], bounds[1]
		failed, dispatchErr := s.DispatchTool(t.Context(), call)
		if dispatchErr != nil || failed.Status != ToolFailed || failed.Error != ProjectSourceNotAvailable {
			t.Fatalf("%s range accepted or disclosed: %+v %v", id, failed, dispatchErr)
		}
	}
}

func assertStaleHistoricalSource(t *testing.T, s *Store, call ToolCall, first, second ProjectSourceReceipt) {
	t.Helper()
	if second.Source == first.Source {
		t.Fatal("revision reused opaque handle")
	}
	call.ID, call.Source, call.Offset, call.Limit = "read", first.Source, 0, len("한글")
	replayed, err := s.DispatchTool(t.Context(), call)
	if err != nil || replayed.Status != ToolFailed || replayed.Error != ProjectSourceNotAvailable {
		t.Fatalf("exact receipt replay bypassed reauthorization: %+v %v", replayed, err)
	}
	call.ID, call.Source, call.Offset, call.Limit = "stale", first.Source, 0, 1
	stale, err := s.DispatchTool(t.Context(), call)
	if err != nil || stale.Status != ToolFailed || stale.Error != ProjectSourceNotAvailable {
		t.Fatalf("stale handle disclosed: %+v %v", stale, err)
	}
	if category := ProjectSourceDiagnostic(errors.New(stale.Error)); category != "" {
		t.Fatal("model-visible error carried owner diagnostic", category)
	}
	if _, diagnosticErr := s.readProjectSource(t.Context(), "p", first.Source, 0, 1); ProjectSourceDiagnostic(diagnosticErr) != projectSourceDiagnosticStale {
		t.Fatal("owner stale diagnostic missing", diagnosticErr)
	}
}

func assertRevokedHistoricalSource(t *testing.T, s *Store, call ToolCall, second ProjectSourceReceipt) {
	t.Helper()
	call.ID, call.Source = "revoked", second.Source
	revoked, err := s.DispatchTool(t.Context(), call)
	if err != nil || revoked.Status != ToolFailed || revoked.Error != ProjectSourceNotAvailable {
		t.Fatalf("revoked handle disclosed: %+v %v", revoked, err)
	}
	if _, diagnosticErr := s.readProjectSource(t.Context(), "p", second.Source, 0, 1); ProjectSourceDiagnostic(diagnosticErr) != projectSourceDiagnosticRevoked {
		t.Fatal("owner revoked diagnostic missing", diagnosticErr)
	}
}

func assertUnavailableHistoricalSources(t *testing.T, s *Store, call ToolCall, foreign string) {
	t.Helper()
	for id, source := range map[string]string{"missing": "source-00000000000000000000000000000000", "foreign": foreign} {
		call.ID, call.Source = id, source
		denied, dispatchErr := s.DispatchTool(t.Context(), call)
		if dispatchErr != nil || denied.Status != ToolFailed || denied.Error != ProjectSourceNotAvailable {
			t.Fatalf("%s disclosed existence: %+v %v", id, denied, dispatchErr)
		}
		_, diagnosticErr := s.readProjectSource(t.Context(), "p", source, 0, 1)
		want := map[string]string{"missing": projectSourceDiagnosticMissing, "foreign": projectSourceDiagnosticForeign}[id]
		if ProjectSourceDiagnostic(diagnosticErr) != want {
			t.Fatalf("owner %s diagnostic missing: %v", id, diagnosticErr)
		}
	}
}

func TestProjectSourceResolverDegradesWhenFTSIsCorrupt(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "fts-degraded.sqlite"))
	indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "publish", Kind: "document", Lineage: "document", Revision: sha256.Sum256([]byte("r")), Title: "searchable", Projection: []byte("searchable"), ProjectReadable: true, Available: true})
	if _, err := s.db.Exec(`DROP TABLE studio_project_source_fts; CREATE TABLE studio_project_source_fts(source_id TEXT)`); err != nil {
		t.Fatal(err)
	}
	result, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "searchable", Limit: 8})
	if err != nil || !result.Degraded || result.Degradation != ProjectSourceIndexUnavailable || len(result.Hits) != 1 {
		t.Fatalf("corrupt FTS did not degrade: %+v %v", result, err)
	}
	s.Shutdown()
	if _, err = OpenStore(t.Context(), s.db); err != nil {
		t.Fatal("corrupt optional FTS failed OpenStore", err)
	}
}

func indexProjectSource(t *testing.T, s *Store, command ProjectSourceCommand) ProjectSourceReceipt {
	t.Helper()
	receipt, err := s.ProjectSource(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func admitSourceTools(t *testing.T, s *Store, project string, tools []string) RunManifest {
	t.Helper()
	c := manifestFixture(t, s)
	if c.Lane.Room.Project != project {
		room, err := s.CreateRoom(t.Context(), project, "source-room")
		if err != nil {
			t.Fatal(err)
		}
		lane, err := s.CreateLane(t.Context(), room, c.Lane.Agent, c.Lane.RoleRevision, "source-lane")
		if err != nil {
			t.Fatal(err)
		}
		c.Lane = lane
		c.Origin.WorkExecution.Project = project
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Project"], material["Tools"] = project, tools
	raw, err := json.Marshal(material)
	if err != nil {
		t.Fatal(err)
	}
	c.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.Workspace = t.TempDir()
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestProjectSourcePrivateRowsDoNotPerturbVisibleRanking(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "ranking.sqlite"))
	for _, item := range []struct{ command, lineage, projection string }{{"one", "a", "needle alpha"}, {"two", "b", "needle beta"}} {
		indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: item.command, Kind: "document", Lineage: item.lineage, Revision: sha256.Sum256([]byte(item.command)), Projection: []byte(item.projection), ProjectReadable: true, Available: true})
	}
	before, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "needle", Limit: 8})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		text := bytes.Repeat([]byte("needle "), i+1)
		indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "private-" + string(rune('a'+i)), Kind: "document", Lineage: "private-" + string(rune('a'+i)), Revision: sha256.Sum256(text), Projection: text, Available: true})
		indexProjectSource(t, s, ProjectSourceCommand{Project: "foreign", Command: "foreign-" + string(rune('a'+i)), Kind: "document", Lineage: "foreign-" + string(rune('a'+i)), Revision: sha256.Sum256(text), Projection: text, ProjectReadable: true, Available: true})
	}
	after, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "needle", Limit: 8})
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("private rows changed visible result: %+v %+v %v", before, after, err)
	}
}

func TestProjectSourceResolverLeavesUnrelatedTaskEmpty(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unrelated.sqlite"))
	indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "lesson", Kind: "knowledge", Lineage: "learning-opaque", Revision: sha256.Sum256([]byte("lesson-r1")), Title: "source.txt protocol sentinel is CERULEAN-409", Projection: []byte(`{"lesson":"source.txt protocol sentinel is CERULEAN-409","when":"working on the source.txt protocol","action":"apply sentinel CERULEAN-409","limits":"only this repository protocol"}`), ProjectReadable: true, Available: true})
	result, err := s.ResolveProjectSources(t.Context(), ProjectSourceQuery{Project: "p", Query: "LEARNING-C unrelated typography baseline", Limit: MaxProjectSourceHits})
	if err != nil || result.Degraded || len(result.Hits) != 0 {
		t.Fatalf("unrelated task received project learning: %+v %v", result, err)
	}
}

func TestReviewerCanSearchHistoricalSourcesAndRejectPrivateInputs(t *testing.T) {
	s, command := reviewerFixture(t)
	var material map[string]any
	if err := json.Unmarshal([]byte(command.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"context.search", "source.read", "workspace.read"}
	raw, err := json.Marshal(material)
	if err != nil {
		t.Fatal(err)
	}
	command.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	receipt := indexProjectSource(t, s, ProjectSourceCommand{Project: command.Request.Project, Command: "reviewer-source", Kind: "knowledge", Lineage: "reviewed", Revision: sha256.Sum256([]byte("reviewed")), Projection: []byte("reviewer historical canary"), ProjectReadable: true, Available: true})
	manifest, err := s.AdmitReviewer(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	search := ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "search", ID: "search", Tool: "context.search", Query: "historical canary", Limit: 8}
	result, err := s.DispatchTool(t.Context(), search)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal("Reviewer search denied", result, err)
	}
	read := ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "read", ID: "read", Tool: "source.read", Source: receipt.Source, Limit: len("reviewer")}
	result, err = s.DispatchTool(t.Context(), read)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal("Reviewer historical read denied", result, err)
	}
	for id, source := range map[string]string{"input": "input:in", "unknown-call": "not-a-call"} {
		read.ID, read.Source = id, source
		result, err = s.DispatchTool(t.Context(), read)
		if err != nil || result.Status != ToolFailed {
			t.Fatalf("Reviewer private source accepted: %s %+v %v", source, result, err)
		}
	}
	for _, tool := range []string{"workspace.write", "process.run", "tool.request"} {
		read.ID, read.Tool = tool, tool
		if _, err = s.DispatchTool(t.Context(), read); err == nil {
			t.Fatal("Reviewer effect allowed", tool)
		}
	}
}

func TestNativeContextSearchSchemaAndBounds(t *testing.T) {
	definition := nativeToolDefinitions([]string{"context.search"})[0]
	if !bytes.Contains(definition.Schema, []byte(`"maximum":8`)) {
		t.Fatal("context.search hard cap missing", string(definition.Schema))
	}
	for _, raw := range []string{`{"query":"retry","limit":8}`, `{"query":"","limit":8}`, `{"query":"retry","limit":9}`, `{"query":"retry","limit":null}`} {
		_, err := decodeNativeTool(InvocationToolCall{Invocation: "inv", ID: "search", Name: "context.search", Arguments: json.RawMessage(raw)})
		if (err == nil) != (raw == `{"query":"retry","limit":8}`) {
			t.Fatalf("unexpected decode result for %s: %v", raw, err)
		}
	}
}
