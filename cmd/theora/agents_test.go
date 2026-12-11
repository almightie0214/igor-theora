package main_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type agentGraph struct {
	store.ConversationAgents
	Background []sandbox.Job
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
	data := c.call("POST", "/api/conversations", map[string]string{"repo": p.repo, "task": id, "text": "Discuss the index."}, 200)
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
	if len(g.Tasks) != 1 || g.Tasks[0].ID != id || g.Tasks[0].Reason != "passed" {
		t.Fatalf("conversation Tasks: %+v", g.Tasks)
	}
	task := g.Tasks[0]
	if len(task.Pieces) != 1 || task.Pieces[0].ID != "p1" || task.Pieces[0].Status != "done" {
		t.Fatalf("pieces: %+v", task.Pieces)
	}
	want := map[string]string{"orchestrator": "planner", "implementer": "author", "reviewer": "review"}
	seen := map[string]bool{}
	for _, s := range task.Sessions {
		if s.EndedAt == nil {
			t.Fatalf("session %d of an ended Task is still open", s.ID)
		}
		if s.Role == "implementer" && (s.Piece == nil || *s.Piece != "p1") {
			t.Fatalf("implementer without its piece: %+v", s)
		}
		if s.Model != want[s.Role] || s.Provider != "codex" {
			t.Fatalf("%s session answered by %s/%s", s.Role, s.Provider, s.Model)
		}
		seen[s.Role] = true
	}
	if len(seen) != len(want) {
		t.Fatalf("session roles %v, want %v", seen, want)
	}
}
