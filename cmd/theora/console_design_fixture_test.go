package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"os"
	"testing"
	"time"
)

func caseConsolePartialRevision(t *testing.T) {
	for _, tc := range []struct {
		name, route string
		body        consoleRow
	}{
		{"limits", "/settings/limits", consoleRow{"max_parallel_tasks": 3, "compaction_percent": 80, "run_idle_timeout": "30m", "human_wait": "20m"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			dir, _, c, h := writeConsole(t)
			writeTestFile(t, settingsPath(), "{}")
			settings, err := consoleSettings(dir)
			designOK(t, err)
			tc.body["revision"] = settings["revision"]
			wakes, published := 0, ""
			c.wakeEngine = func(string, string) {
				wakes++
				data, err := os.ReadFile(settingsPath())
				if err != nil {
					t.Error(err)
					return
				}
				published = fmt.Sprintf("%x", sha256.Sum256(data))
				if _, _, err := config.SaveJudgeCap(settingsPath(), 7, published); err != nil {
					t.Error(err)
				}
			}
			out := consolePost(h, tc.route, string(mustJSON(t, tc.body)))
			var response consoleRow
			designOK(t, json.Unmarshal(out.Body.Bytes(), &response))
			if out.Code != 200 || wakes != 1 || published == "" || response["revision"] != published || response["previous_revision"] != settings["revision"] {
				t.Fatal("response must return its publication, not a later writer", out.Code, out.Body, published, wakes)
			}
			before := readFileString(t, settingsPath())
			if fmt.Sprintf("%x", sha256.Sum256([]byte(before))) == published {
				t.Fatal("intervening writer did not change revision")
			}
			tc.body["revision"] = published
			out = consolePost(h, tc.route, string(mustJSON(t, tc.body)))
			if out.Code != 409 || wakes != 1 || readFileString(t, settingsPath()) != before {
				t.Fatal("stale save changed file or woke engine", out.Code, out.Body, wakes)
			}
		})
	}
}

func designConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s, c, h := writeConsole(t)
	return dir, s, c, h
}

func designConsoleRun(t *testing.T, s *store.Store, at time.Time) (int64, int64, int64) {
	ctx := context.Background()
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	var chat int64
	if len(chats) == 0 {
		chat, err = s.AddDesignChat(ctx, at)
		designOK(t, err)
	} else {
		chat = chats[0].ID
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "파일을 고쳐 줘"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	if _, err := s.ClaimDesignQueue(ctx, chat, turn.ID, turn.EditVersion, run, at); err != nil {
		t.Fatal(err)
	}
	return chat, turn.ID, run
}

func designFinished(t *testing.T, s *store.Store, turn, run int64) {
	ctx := context.Background()
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", "", time.Now()))
	designOK(t, s.AnswerDesignTurn(ctx, turn, run, "파일을 고쳤습니다", store.DesignTurnMeta{Notice: store.DesignSteeredText}, time.Now()))
}

func designNote(t *testing.T, s *store.Store, run int64, note any, at time.Time) {
	raw, err := json.Marshal(note)
	designOK(t, err)
	designOK(t, s.AppendEvent(context.Background(), run, "note", string(raw), at))
}
