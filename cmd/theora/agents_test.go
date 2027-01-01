package main_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type agentGraph struct {
	store.ConversationAgents
	Background []conversation.Job
}

// nextEvent returns the next event of kind whose data contains want.
func nextEvent(t *testing.T, events consoleEvents, kind, want string) consoleEvent {
	t.Helper()
	for {
		e := events.next(t, kind+" "+want)
		if e.Kind == kind && strings.Contains(e.Data, want) {
			return e
		}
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
	c.listChatModels()
	data := c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": p.repo, "task": id, "text": "Discuss the index.", "mode": "full"}, 200)
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	c.waitReply(events, path, answer)
	if err := p.run(t.Context(), id, testdir.ByModel(taskAnswers())); err != nil {
		t.Fatal(err)
	}

	nextEvent(t, events, "session", `"task":"`+id+`"`)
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
	if task.Model != "review" || task.Provider != "openai" {
		t.Fatalf("what answered last in the Task: %s by %s", task.Model, task.Provider)
	}
	// Each session with its piece, the model of its last answer, and whether it ended.
	var sessions []string
	for _, s := range task.Sessions {
		sessions = append(sessions, fmt.Sprintf("%s %s %s ended=%t", s.Role, *cmp.Or(s.Piece, new("-")), s.Model, s.EndedAt != nil))
	}
	want := []string{"orchestrator - planner ended=true", "implementer p1 author ended=true", "reviewer - review ended=true"}
	if !slices.Equal(sessions, want) {
		t.Fatalf("sessions %q, want %q", sessions, want)
	}
}
