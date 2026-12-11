package main_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type agentGraph struct {
	store.ConversationAgents
	Background []conversation.Job
}

// nextEvent returns the next event of kind whose data contains want; it fails only when no event arrives for 30 s.
func nextEvent(t *testing.T, events <-chan consoleEvent, kind, want string) consoleEvent {
	t.Helper()
	for {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatalf("event stream closed waiting for %s %s", kind, want)
			}
			if e.Kind == kind && strings.Contains(e.Data, want) {
				return e
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("no event while waiting for %s %s", kind, want)
		}
	}
}

// checkSessionEvents waits until each session change the graph shows reached the console's events.
func checkSessionEvents(t *testing.T, events <-chan consoleEvent, task store.AgentTask) {
	t.Helper()
	missing := map[string]bool{}
	for _, s := range task.Sessions {
		missing[s.Role+" 시작"], missing[s.Role+" 모델 "+s.Model], missing[s.Role+" 끝 "+*s.EndReason] = true, true, true
	}
	for len(missing) > 0 {
		var e store.Event
		if err := json.Unmarshal([]byte(nextEvent(t, events, "session", `"task":"`+task.ID+`"`).Data), &e); err != nil {
			t.Fatal(err)
		}
		delete(missing, e.Summary)
	}
}

// Behavior 103: after a conversation's Task runs its pieces, the agent graph names each
// role and session with the model that answered for it.
func TestConversationAgentGraph(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	const answer = "Ready to discuss the index."
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": testdir.Fixed(testdir.Text(answer))}))
	c := startConsole(t, p.home, p.profile, model)
	events := c.events(t.Context(), "")
	var created struct{ ID string }
	// Full mode opens no srt sandbox; this test does not hold the srt lock.
	data := c.call("POST", "/api/conversations", map[string]string{"repo": p.repo, "task": id, "text": "Discuss the index.", "mode": "full"}, 200)
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	c.waitReply(events, path, answer)
	if err := p.run(t.Context(), id, testdir.ByModel(taskAnswers())); err != nil {
		t.Fatal(err)
	}

	var g agentGraph
	c.get(path+"/agents", &g)
	if g.Background == nil || len(g.Background) != 0 {
		t.Fatalf("background commands of a conversation that started none: %+v", g.Background)
	}
	if i := slices.IndexFunc(g.Roles, func(r store.RoleModel) bool { return r.Role == "assistant" }); i < 0 || g.Roles[i].Model != "chat" || g.Roles[i].Calls < 1 {
		t.Fatalf("assistant model: %+v", g.Roles)
	}
	if len(g.Tasks) != 1 {
		t.Fatalf("conversation Tasks: %+v", g.Tasks)
	}
	task := g.Tasks[0]
	if got := fmt.Sprintf("%s %s %+v", task.ID, task.Reason, task.Pieces); got != id+" passed [{ID:p1 Status:done Reviews:0}]" {
		t.Fatalf("Task and pieces: %s", got)
	}
	// Each session with its piece, the model of its last answer, and whether it ended.
	var sessions []string
	for _, s := range task.Sessions {
		sessions = append(sessions, fmt.Sprintf("%s %s %s/%s ended=%t", s.Role, *cmp.Or(s.Piece, new("-")), s.Provider, s.Model, s.EndedAt != nil))
	}
	want := []string{"orchestrator - codex/planner ended=true", "implementer p1 codex/author ended=true", "reviewer - codex/review ended=true"}
	if !slices.Equal(sessions, want) {
		t.Fatalf("sessions %q, want %q", sessions, want)
	}
	checkSessionEvents(t, events, task)
}
