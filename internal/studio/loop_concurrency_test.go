package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestAgentLoopIndependentRunsAndCancel(t *testing.T) {
	s, first, port := loopFixture(t)
	ctx := context.Background()
	m, err := s.Manifest(ctx, first.Lane, first.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	material, err := CaptureCrewMaterial(a.Crew, a.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	a.Origin.NodeRun.RunID = "parallel-node"
	a.Origin.NodeRun.Node = "independent-node"
	a.Origin.NodeRun.Material.Node = []byte(`{"ID":"independent-node"}`)
	a.Execution.Workspace = t.TempDir()
	second, err := s.Admit(ctx, AdmissionCommand{Lane: a.Lane, Origin: a.Origin, Crew: material, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		entered <- struct{}{}
		select {
		case <-release:
			replyLoop(w, reviewTerminal)
		case <-req.Context().Done():
		}
	}))
	defer server.Close()
	var once sync.Once
	releaseAll := func() { once.Do(func() { close(release) }) }
	defer releaseAll()
	executor := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	done1, done2 := make(chan LoopResult, 1), make(chan LoopResult, 1)
	go func() { r, _ := executor.Execute(cancelled, first); done1 <- r }()
	waitLoopSignal(t, entered)
	if _, err = executor.Execute(ctx, first); err == nil {
		t.Fatal("concurrent duplicate admitted")
	}
	next := first
	next.Run = second.ID
	go func() { r, _ := executor.Execute(ctx, next); done2 <- r }()
	waitLoopSignal(t, entered)
	cancel()
	select {
	case r := <-done1:
		if r.Outcome == "completed" {
			t.Fatal("cancel completed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel stalled")
	}
	releaseAll()
	select {
	case r := <-done2:
		if r.Outcome != "completed" {
			t.Fatalf("other Run affected: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("other Run stalled")
	}
}

func waitLoopSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("Runs serialized across HTTP")
	}
}
