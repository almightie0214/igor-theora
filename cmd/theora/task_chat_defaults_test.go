package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTaskChatDefaults(t *testing.T) {
	for _, pick := range []string{"last pick", "default", "unresolved model"} {
		t.Run(pick, func(t *testing.T) { taskQuestionInitialModel(t, pick) })
	}

}

func taskQuestionInitialModel(t *testing.T, pick string) {
	testHome(t)
	dir, s, _, _ := designConsole(t)
	ctx := contractContext(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	before, err := s.HumanQuestions(ctx, ref)
	designOK(t, err)
	writeTestFile(t, settingsPath(), designRoomConfig)
	want := "first"
	if pick == "last pick" {
		writeTestFile(t, settingsFileIn("design-model.json"), designSecondPick)
		want = "second"
	}
	if pick == "unresolved model" {
		writeTestFile(t, settingsPath(), `{"roles":{"reviewer":{"provider":"codex","model":"unknown-window","effort":"high"}}}`)
		want = ""
	}
	err = resetQuestionDefaults(t, dir, s)
	designOK(t, err)
	after, err := s.HumanQuestions(ctx, ref)
	designOK(t, err)
	checkTaskQuestionUnchanged(t, before, after, question)
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 {
		t.Fatal("missing question room", chats)
	}
	room, turns, err := s.DesignChat(ctx, chats[0].ID)
	designOK(t, err)
	if len(turns) != 1 || turns[0].TaskQuestionSeq != question || turns[0].Answer != "choose path\nhuman only\nselect this" {
		t.Fatal("initial model dropped question text", turns)
	}
	checkTaskQuestionInitialModel(t, room.Model, want)
	taskQuestionExistingSelection(t, dir, s, room.ID, question)
}

func checkTaskQuestionUnchanged(t *testing.T, before, after []store.HumanQuestion, question int64) {
	if len(before) != 1 || len(after) != 1 {
		t.Fatal("defaults changed question membership", before, after)
	}
	// Display is a derived link; the canonical event and its original text stay unchanged.
	before[0].Display = after[0].Display
	if !reflect.DeepEqual(before, after) || after[0].Seq != question {
		t.Fatal("defaults changed the canonical question", before, after)
	}
}

func checkTaskQuestionInitialModel(t *testing.T, value, want string) {
	if want == "" {
		if value != "" {
			t.Fatal("unresolved model replaced with an invented selection", value)
		}
		return
	}
	var model config.RoleWindow
	designOK(t, json.Unmarshal([]byte(value), &model))
	expected := map[string]config.RoleWindow{
		"first":  {Provider: "codex", Model: "first", Effort: "high", ContextTokens: 1234},
		"second": {Provider: "codex", Model: "second", Effort: "low", ServiceTier: "priority", ContextTokens: 2345},
	}[want]
	if model != expected {
		t.Fatal("wrong initial selection", model, expected)
	}
}

func resetQuestionDefaults(t *testing.T, dir string, s *store.Store) error {
	cfg := config.Default(dir, config.DefaultRoles(dir))
	role := engine.Role{Provider: "codex", Model: "gpt-6.1-sol", ContextTokens: 1050000}
	deps := engine.Deps{Store: s, ProjectPath: dir, Branch: "main", Git: hostGit{chatWriteGit: chatWriteGit{dir: dir}},
		Provider: &chatWriteProvider{}, Clock: chatWriteClock{at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role},
		Logger:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		TaskChatDefaults: func(context.Context) (string, error) { return taskChatDefaults(dir) }}
	return engine.New(deps).Reset(contractContext(t))
}

func taskQuestionExistingSelection(t *testing.T, dir string, s *store.Store, chat, question int64) {
	ctx, at := contractContext(t), time.Now()
	writeTestFile(t, settingsPath(), designRoomConfig)
	writeTestFile(t, settingsFileIn("design-model.json"), designSecondPick)
	designOK(t, s.SetDesignChatModel(ctx, chat, "explicit selection", at))
	designOK(t, resetQuestionDefaults(t, dir, s))
	room, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if room.Model != "explicit selection" || len(turns) != 1 || turns[0].TaskQuestionSeq != question {
		t.Fatal("reset overwrote an existing selection", room, turns)
	}
}
