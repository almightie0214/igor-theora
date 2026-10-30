package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTaskChatDefaults(t *testing.T) {
	for _, pick := range []string{"last pick", "default", "unresolved model", "settings error"} {
		t.Run(pick, func(t *testing.T) { taskQuestionInitialModel(t, pick) })
	}
	for _, prior := range []bool{false, true} {
		for _, removeFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("prior=%t/remove-first=%t", prior, removeFirst), func(t *testing.T) {
				taskQuestionFolderOrder(t, prior, removeFirst)
			})
		}
	}
}

func taskQuestionInitialModel(t *testing.T, pick string) {
	testHome(t)
	dir, s, _, _ := assistantConsole(t)
	ctx := contractContext(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	designOK(t, s.ActivateTaskInputs(ctx))
	before, err := s.HumanQuestions(ctx, ref)
	designOK(t, err)
	writeTestFile(t, settingsPath(), designRoomConfig)
	want, wantMode := "first", "sandbox"
	if pick == "last pick" {
		writeTestFile(t, settingsFileIn("design-model.json"), designSecondPick)
		designOK(t, config.SaveAssistantSettings(settingsPath(), "", "unrestricted", nil, 0.8, nil, nil))
		want, wantMode = "second", "unrestricted"
	}
	if pick == "unresolved model" {
		writeTestFile(t, settingsPath(), `{"roles":{"reviewer":{"provider":"codex","model":"unknown-window","effort":"high"}}}`)
		want = ""
	}
	if pick == "settings error" {
		writeTestFile(t, settingsPath(), `{"assistant":{"mode":"invalid","detect_threshold":0.8}}`)
	}
	err = resetQuestionDefaults(t, dir, s)
	if pick == "settings error" {
		if err == nil {
			t.Fatal("invalid settings reported successful display")
		}
		chats, readErr := s.DesignChats(ctx)
		designOK(t, readErr)
		if len(chats) != 0 {
			t.Fatal("invalid settings created a room", chats)
		}
		writeTestFile(t, settingsPath(), designRoomConfig)
		err = resetQuestionDefaults(t, dir, s)
	}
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
	if room.Mode != wantMode {
		t.Fatal("wrong default mode", room.Mode, wantMode)
	}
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
		Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role},
		Logger:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		TaskChatDefaults: func(context.Context) (string, string, error) { return taskChatDefaults(dir) }}
	return engine.New(deps).Reset(contractContext(t))
}

func taskQuestionExistingSelection(t *testing.T, dir string, s *store.Store, chat, question int64) {
	ctx, at := contractContext(t), time.Now()
	writeTestFile(t, settingsPath(), designRoomConfig)
	writeTestFile(t, settingsFileIn("design-model.json"), designSecondPick)
	folders := []string{t.TempDir()}
	designOK(t, s.SetDesignChatModel(ctx, chat, "explicit selection", at))
	designOK(t, s.SetDesignChatScope(ctx, chat, "unrestricted", folders, at))
	designOK(t, resetQuestionDefaults(t, dir, s))
	room, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if room.Model != "explicit selection" || room.Mode != "unrestricted" || !reflect.DeepEqual(room.Folders, folders) || len(turns) != 1 || turns[0].TaskQuestionSeq != question {
		t.Fatal("reset overwrote an existing selection", room, turns)
	}
}

func taskQuestionFolderOrder(t *testing.T, prior, removeFirst bool) {
	testHome(t)
	dir, s, c, h := assistantConsole(t)
	ctx := contractContext(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	designOK(t, s.ActivateTaskInputs(ctx))
	c.wakeEngine = func(string, string) {}
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	folder := t.TempDir()
	setTaskQuestionFolders(t, h, []string{folder})
	if !labels[folder] {
		t.Fatal("fixture default D was not labeled")
	}
	// Capture model/mode before removal, so a late writer has the old snapshot.
	model, mode, err := taskChatDefaults(dir)
	designOK(t, err)
	publish := taskQuestionPublisher(t, s, ref, prior, model, mode)
	ready, release := make(chan struct{}), make(chan struct{})
	type result struct {
		chat int64
		err  error
	}
	done := make(chan result, 1)
	go func() {
		close(ready)
		select {
		case <-release:
			chat, err := publish()
			done <- result{chat, err}
		case <-ctx.Done():
			done <- result{err: ctx.Err()}
		}
	}()
	awaitSignal(t, ready)
	if removeFirst {
		setTaskQuestionFolders(t, h, []string{})
	}
	close(release)
	var out result
	select {
	case out = <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	designOK(t, out.err)
	chat := out.chat
	if !removeFirst {
		setTaskQuestionFolders(t, h, []string{})
	}
	room, _, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if room.Folders == nil || len(room.Folders) != 0 || room.Mode != mode || room.Model != model || labels[folder] {
		t.Fatal("late question restored removed default D", room, labels)
	}
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	cfg, err := config.Load(projectConfigPath(dir))
	designOK(t, err)
	if len(chatLabelFolders(chats, cfg.Assistant)) != 0 {
		t.Fatal("question contributes to the label union", chats)
	}
	checkTaskQuestionExplicitScope(t, s, h, chat, folder, labels)
}

func checkTaskQuestionExplicitScope(t *testing.T, s *store.Store, h http.Handler, chat int64, folder string, labels map[string]bool) {
	chatPost(t, h, "/design/scope", consoleRow{"chat": chat, "mode": "sandbox", "folders": []string{folder}}, 200)
	room, _, err := s.DesignChat(contractContext(t), chat)
	designOK(t, err)
	if !reflect.DeepEqual(room.Folders, []string{folder}) || !labels[folder] {
		t.Fatal("explicit UI scope did not save and label D", room, labels)
	}
	setTaskQuestionFolders(t, h, []string{})
	if !labels[folder] {
		t.Fatal("default removal released explicitly assigned D")
	}
	chatPost(t, h, "/design/scope", consoleRow{"chat": chat, "mode": "sandbox", "folders": []string{}}, 200)
	if labels[folder] {
		t.Fatal("explicit removal kept unused D")
	}
}

func setTaskQuestionFolders(t *testing.T, h http.Handler, folders []string) {
	chatPost(t, h, "/settings/assistant", consoleRow{"mode": "sandbox", "folders": folders, "detect_threshold": 0.8}, 200)
}

func taskQuestionPublisher(t *testing.T, s *store.Store, ref graph.TaskRef, prior bool, model, mode string) func() (int64, error) {
	ctx, at := contractContext(t), time.Now()
	if prior {
		question := consoleHumanQuestion(t, s, ref)
		return func() (int64, error) {
			chat, _, err := s.PutTaskQuestion(ctx, ref, question, model, mode, "choose path\nhuman only\nselect this", at)
			return chat, err
		}
	}
	parent, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	designOK(t, err)
	const body = `{"advisor_question":"Which account?"}`
	designOK(t, s.AppendEvent(ctx, parent, "note", body, at))
	events, err := s.Events(ctx, parent)
	designOK(t, err)
	source := events[len(events)-1].Seq
	child, err := s.StartAdvisor(ctx, parent, source, "question", body, at)
	designOK(t, err)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","category":"account","need":"Choose account","reason":"Human choice","recommendation":"Select account"}`, source)
	return func() (int64, error) {
		_, chat, err := s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", result, store.Usage{}, at, model, mode, "T-4 · 필요: Choose account\n이유: Human choice\n추천: Select account")
		return chat, err
	}
}
