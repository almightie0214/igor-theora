package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCodexAgentComposition(t *testing.T) {
	s, c, reserve := productionRouteSetup(t, false)
	manifest, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	source := []byte(strings.Repeat("bounded-source-", activeProjectionExcerptBytes) + "durable-tail-canary")
	if err = os.WriteFile(filepath.Join(manifest.Admission.Execution.Workspace, "x"), source, 0600); err != nil {
		t.Fatal(err)
	}
	fixture := &codexCompositionObservationFixture{t: t, source: source}
	server := httptest.NewServer(fixture)
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, reserve)
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "production", WindowSteps: 10}}
	result, err := agent.ExecuteCodex(context.Background(), command, httpExecutor)
	if err != nil || result.Outcome != "completed" || fixture.calls != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fixture.calls, err)
	}
	evidence := readCodexCompositionEvidence(t, s)
	assertCodexCompositionEvidence(t, s, c, evidence, fixture.bodies, fixture.source)
	before := codexCompositionEvidenceCounts(t, s, c.Run)
	if replay, replayErr := agent.ExecuteCodex(context.Background(), command, httpExecutor); replayErr != nil || !reflect.DeepEqual(replay, result) || fixture.calls != 2 {
		t.Fatalf("replay sent HTTP: calls=%d err=%v", fixture.calls, replayErr)
	}
	if after := codexCompositionEvidenceCounts(t, s, c.Run); after != before {
		t.Fatal("replay duplicated durable evidence", before, after)
	}
}

type codexCompositionObservationFixture struct {
	t      *testing.T
	calls  int
	bodies [][]byte
	source []byte
}

func (f *codexCompositionObservationFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls++
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Error(err)
	}
	f.bodies = append(f.bodies, body)
	if f.calls == 1 {
		fmt.Fprint(w, codecStream())
		return
	}
	fmt.Fprint(w, strings.Replace(nativeFinalStream(), `"input_tokens":3`, `"input_tokens":3,"input_tokens_details":{"cached_tokens":1}`, 1))
}

func readCodexCompositionEvidence(t *testing.T, s *Store) []DispatchEvidence {
	t.Helper()
	rows, err := s.db.Query(`SELECT evidence FROM studio_http_responses WHERE kind='response' ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var evidence []DispatchEvidence
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var item DispatchEvidence
		if err = json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}
		evidence = append(evidence, item)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return evidence
}

func assertCodexCompositionEvidence(t *testing.T, s *Store, c CodexDispatchCommand, evidence []DispatchEvidence, bodies [][]byte, source []byte) {
	t.Helper()
	if len(evidence) != 2 || len(bodies) != 2 {
		t.Fatal("dispatch evidence count", len(evidence), len(bodies))
	}
	first, second := evidence[0], evidence[1]
	projection := struct {
		BeforeBytes, AfterBytes, Items, FinalBytes, Estimated bool
	}{second.Context.PreProjectionPublicBytes > second.Context.ProjectedPublicBytes, second.Context.ProjectedPublicBytes != 0, second.Context.PreProjectionPublicItems == second.Context.ProjectedPublicItems, second.Context.EnvelopeBytes == len(bodies[1]), second.Context.EstimatedInputTokens != 0}
	if projection != (struct {
		BeforeBytes, AfterBytes, Items, FinalBytes, Estimated bool
	}{true, true, true, true, true}) || second.Context.ProjectionSource == "" {
		t.Fatal("projection/final envelope observation incomplete", second.Context)
	}
	if !bytes.Contains(bodies[1], []byte(`\"projection\"`)) || bytes.Contains(bodies[1], []byte("durable-tail-canary")) {
		t.Fatal("second envelope did not carry only the bounded source-linked result")
	}
	var original []byte
	if err := s.db.QueryRow(`SELECT source FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&original); err != nil || !bytes.Equal(original, source) {
		t.Fatal("durable Tool source changed", err)
	}
	binding := struct{ Present, Prefix, Cache bool }{first.Context.StablePrefixDigest != [32]byte{}, first.Context.StablePrefixDigest == second.Context.StablePrefixDigest, first.Context.CacheBindingDigest == second.Context.CacheBindingDigest}
	if binding != (struct{ Present, Prefix, Cache bool }{true, true, true}) {
		t.Fatal("dynamic projection changed stable/cache binding")
	}
	input, inputKnown := invocationMeasureValue(second.OAuth.Result.Usage.Input)
	cache, cacheKnown := invocationMeasureValue(second.OAuth.Result.Usage.CacheRead)
	usage := struct {
		FirstUnknown, InputKnown, CacheKnown bool
		Input, Cache                         uint64
	}{first.OAuth.Result.Usage.CacheRead.Value == nil, inputKnown, cacheKnown, input, cache}
	if usage != (struct {
		FirstUnknown, InputKnown, CacheKnown bool
		Input, Cache                         uint64
	}{true, true, true, 3, 1}) {
		t.Fatal("provider input/cache usage certainty lost")
	}
	head, err := s.ContextHead(t.Context(), c.Lane, c.Run)
	if err != nil || !reflect.DeepEqual(head.Observation, second.Context) {
		t.Fatal("bound Context View observation differs from dispatch evidence", err)
	}
}

func invocationMeasureValue(measure InvocationMeasure) (uint64, bool) {
	if measure.Value == nil {
		return 0, false
	}
	return *measure.Value, true
}

func codexCompositionEvidenceCounts(t *testing.T, s *Store, run AgentRunID) (out [3]int) {
	t.Helper()
	for i, query := range []string{
		`SELECT count(*) FROM studio_context_views WHERE run_id=?`,
		`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`,
		`SELECT count(*) FROM studio_http_responses WHERE dispatch IN (SELECT dispatch FROM studio_http_intents WHERE run_id=?)`,
	} {
		if err := s.db.QueryRow(query, run).Scan(&out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestCodexAgentWithoutWallBudget(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, _ *admittedRoute) {
	})
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, reserve)
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "production", WindowSteps: 10}}
	result, err := agent.ExecuteCodex(context.Background(), command, httpExecutor)
	if err != nil || result.Outcome != "completed" || calls != 1 {
		t.Fatalf("default budget failed before dispatch: outcome=%s calls=%d err=%v", result.Outcome, calls, err)
	}
	if result.Budget == nil || result.Budget.WallMilliseconds == 0 {
		t.Fatal("elapsed telemetry missing")
	}
}

func TestCodexPreparationConcurrentCancelRecovery(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	reserve := port.Reserve
	first := true
	port.Reserve = func(ctx context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		if first {
			first = false
			close(entered)
			<-release
			cancel()
		}
		return reserve(context.WithoutCancel(ctx), b, claim)
	}
	settles := 0
	http := newTestCodexExecutor(s, fixtureDispatchPort{Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		settles++
		return errors.New("fixture settlement interrupted")
	}})
	agent := NewAgentExecutor(s, port)
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
	done := make(chan error, 1)
	go func() { _, err := agent.ExecuteCodex(ctx, command, http); done <- err }()
	<-entered
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	other := NewAgentExecutor(reopened, port)
	otherHTTP := newTestCodexExecutor(reopened, fixtureDispatchPort{})
	if _, err = other.ExecuteCodex(context.Background(), command, otherHTTP); !errors.Is(err, ErrConflict) {
		t.Fatalf("concurrent preparation acquired fence: %v", err)
	}
	close(release)
	if err = <-done; err == nil || settles != 1 {
		t.Fatal("missing failed settlement", err)
	}
	view, err := reopened.ContextHead(context.Background(), c.Lane, c.Run)
	if err != nil || view.Rejected == nil || !view.Rejected.Preparation {
		t.Fatal("missing durable no-send", err)
	}
	if _, err = other.CompleteContextPark(context.Background(), c.Lane, c.Run, view.ID); err == nil {
		t.Fatal("pending settlement released")
	}
	setTestSettlement(otherHTTP, func(_ context.Context, r ReservationResult, e DispatchEvidence) error {
		if !e.OAuth.NoDispatch || r.Binding != view.Rejected.Reservation.Binding {
			t.Error("original identity lost")
		}
		return nil
	})
	if err = otherHTTP.SettleContextPark(context.Background(), c.Lane, c.Run, view.ID); err != nil {
		t.Fatal(err)
	}
	result, err := other.CompleteContextPark(context.Background(), c.Lane, c.Run, view.ID)
	if err != nil || result.Outcome != "preparation_unavailable" || len(result.Dispatches) != 0 {
		t.Fatalf("recovery: %+v %v", result, err)
	}
	if _, err = other.CompleteContextPark(context.Background(), c.Lane, c.Run, view.ID); err != nil {
		t.Fatal("recovery replay", err)
	}
}

func TestTerminalCodexPreparationRecoversNoDispatch(t *testing.T) {
	f := terminalPreparationRecoveryFixture(t)
	ctx := context.Background()
	settled := 0
	http := newTestCodexExecutor(f.store, fixtureDispatchPort{Settle: func(_ context.Context, got ReservationResult, evidence DispatchEvidence) error {
		if got != f.reservation || evidence.OAuth == nil || !evidence.OAuth.NoDispatch {
			t.Fatalf("invalid no-send evidence: %+v %+v", got, evidence)
		}
		settled++
		return nil
	}})
	replayed, err := NewAgentExecutor(f.store, f.reserve).ExecuteCodex(ctx, LoopCommand{Lane: f.command.Lane, Run: f.command.Run, Progress: f.command.Progress}, http)
	if err != nil || !reflect.DeepEqual(replayed, f.result) || settled != 1 {
		t.Fatalf("recovery result=%+v settled=%d err=%v", replayed, settled, err)
	}
	view, err := f.store.ContextHead(ctx, f.command.Lane, f.command.Run)
	if err != nil || view.Rejected == nil || !view.Rejected.Preparation || view.Rejected.Reservation != f.reservation {
		t.Fatal("missing terminal no-send evidence", view, err)
	}
}

type terminalPreparationFixture struct {
	store       *Store
	command     LoopCommand
	reserve     ReservationPort
	reservation ReservationResult
	result      LoopResult
}

func terminalPreparationRecoveryFixture(t *testing.T) terminalPreparationFixture {
	t.Helper()
	s, c, reserve := productionRouteSetup(t, false)
	ctx := context.Background()
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}, CodexComposition: true}
	result, fresh, err := s.beginLoop(ctx, command)
	if err != nil || !fresh {
		t.Fatal("begin loop", fresh, err)
	}
	priorInvocation := fmt.Sprintf("%s-supervisor", c.Run)
	prior, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: priorInvocation, Dispatch: priorInvocation + "-http"}, reserve)
	if err != nil {
		t.Fatal("prior selection", err)
	}
	if _, err = s.db.Exec(`INSERT INTO studio_http_intents(dispatch,run_id,selection,evidence) VALUES(?,?,?,?)`, prior.Binding.Dispatch, c.Run, prior.ID, []byte(`{}`)); err != nil {
		t.Fatal("prior intent", err)
	}
	invocation := fmt.Sprintf("%s-inv-1", c.Run)
	selected, reservation, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: invocation, Dispatch: invocation + "-http"}, reserve)
	if err != nil || reservation.ReservationID == "" {
		t.Fatal("selection", selected.ID, reservation, err)
	}
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.InvocationOrdinal, result.Outcome = c.Run, manifest.Digest, 1, "execution_investigation_required"
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal("terminal preparation", err)
	}
	return terminalPreparationFixture{s, command, reserve, reservation, result}
}

func TestCodexPreparationCapacityNoSend(t *testing.T) {
	s, c, port := productionRouteSetup(t, false, strings.Repeat("large protected objective ", 12000))
	settled := 0
	http := newTestCodexExecutor(s, fixtureDispatchPort{Settle: func(_ context.Context, _ ReservationResult, e DispatchEvidence) error {
		if !e.OAuth.NoDispatch || e.Context.EstimatedInputTokens <= e.Context.ContextTokens-e.Context.ReserveTokens {
			t.Error("not exact capacity refusal")
		}
		settled++
		return nil
	}})
	agent := NewAgentExecutor(s, port)
	result, err := agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, http)
	if err != nil || result.Outcome != string(ContextCapacityExceeded) || settled != 1 || result.Budget.Steps != 0 {
		t.Fatalf("capacity: %+v settled=%d %v", result, settled, err)
	}
	view, err := s.ContextHead(context.Background(), c.Lane, c.Run)
	if err != nil || view.Invocation == nil || !strings.Contains(view.Invocation.Instructions[0], "large protected objective") {
		t.Fatal("protected material lost", err)
	}
}
