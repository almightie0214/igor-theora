package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type designAccepted struct {
	Chat, Turn int64
	Input      map[string]any
}

func postDesignInput(t *testing.T, h http.Handler, path string, input any, code int) designAccepted {
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r := consolePost(h, path, string(data))
	designStatus(t, r, code, "")
	var result designAccepted
	if code == 200 {
		if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func designQueueBody(chat, turn, version int64) map[string]any {
	return map[string]any{"chat": chat, "turn": turn, "edit_version": version}
}

func TestConsoleDesignOriginalRequestRetry(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "first", "request_id": "first"}, 200)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": 123456}, Capabilities: map[string]codex.ModelCapabilities{"chosen": {ReasoningEfforts: []string{"high"}}}}, nil
	}
	original := map[string]any{"chat": first.Chat, "text": "  original \n", "mode": "queue", "request_id": "queued", "model": map[string]string{"provider": "codex", "model": "chosen", "effort": "high"}, "attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte("original bytes")}}}
	queued := postDesignInput(t, h, "/design/send", original, 200)
	edited := designQueueBody(first.Chat, queued.Turn, 0)
	edited["text"] = "edited"
	editedBytes := strings.Repeat("edited bytes", 8000)
	edited["attachments"] = []any{map[string]any{"name": "b.txt", "mime": "text/plain", "data": []byte(editedBytes)}}
	postDesignInput(t, h, "/design/queue/edit", edited, 200)
	// Neither default configuration nor a model catalog is consulted on retry.
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `not JSON`)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("retry queried models")
		return consoleModelList{}, errors.New("offline")
	}
	retry := postDesignInput(t, h, "/design/send", original, 200)
	if retry.Turn != queued.Turn || retry.Input["text"] != "edited" || retry.Input["edit_version"] != float64(1) {
		t.Fatal(retry)
	}
	again := postDesignInput(t, h, "/design/send", map[string]any{"text": "first", "request_id": "first"}, 200)
	if again.Chat != first.Chat || again.Turn != first.Turn {
		t.Fatal(again, first)
	}
	original["attachments"] = []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte("changed bytes")}}
	postDesignInput(t, h, "/design/send", original, 409)
	original["chat"] = int64(0)
	postDesignInput(t, h, "/design/send", original, 409)
	rows, err := s.DesignDeliveries(context.Background(), first.Chat)
	if err != nil || len(rows) != 2 || rows[1].Text != "edited" {
		t.Fatal(rows, err)
	}
	files, err := s.DesignAttachments(context.Background(), first.Chat)
	if err != nil || len(files) != 1 || string(files[0].Data) != editedBytes {
		t.Fatal(files, err)
	}
}

func firstDesignRetry(t *testing.T, h http.Handler) designAccepted {
	body := `{"chat":0,"text":"first","request_id":"first","mode":"queue"}`
	replies := make(chan *httptest.ResponseRecorder, 2)
	for i := 0; i < 2; i++ {
		go func() { replies <- consolePost(h, "/design/send", body) }()
	}
	var first designAccepted
	for i := 0; i < 2; i++ {
		r := <-replies
		designStatus(t, r, 200, "")
		var got designAccepted
		if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = got
		} else if first.Chat != got.Chat || first.Turn != got.Turn {
			t.Fatal(first, got)
		}
	}
	return first
}

func TestConsoleDesignQueueRetry(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	first := firstDesignRetry(t, h)
	replies := make(chan *httptest.ResponseRecorder, 2)
	qbody := map[string]any{"chat": first.Chat, "text": "queued", "mode": "queue", "request_id": "queue"}
	queued := postDesignInput(t, h, "/design/send", qbody, 200)
	retry := postDesignInput(t, h, "/design/send", qbody, 200)
	if retry.Turn != queued.Turn || retry.Input["delivery"] != "queued" {
		t.Fatal(retry)
	}
	edit := designQueueBody(first.Chat, queued.Turn, 0)
	edit["text"] = "changed"
	edits, _ := json.Marshal(edit)
	now, _ := json.Marshal(designQueueBody(first.Chat, queued.Turn, 0))
	go func() { replies <- consolePost(h, "/design/queue/edit", string(edits)) }()
	go func() { replies <- consolePost(h, "/design/queue/now", string(now)) }()
	counts := map[int]int{}
	for i := 0; i < 2; i++ {
		r := <-replies
		counts[r.Code]++
		if r.Code != 200 && r.Code != 409 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatal(counts)
	}
	rows, err := s.DesignDeliveries(context.Background(), first.Chat)
	if err != nil || len(rows) != 2 || rows[1].EditVersion != 1 {
		t.Fatal(rows, err)
	}
	if rows[1].Delivery == "queued" {
		postDesignInput(t, h, "/design/queue/now", designQueueBody(first.Chat, queued.Turn, 1), 200)
		postDesignInput(t, h, "/design/queue/now", designQueueBody(first.Chat, queued.Turn, 1), 200)
	} else {
		postDesignInput(t, h, "/design/queue/now", designQueueBody(first.Chat, queued.Turn, 0), 200)
	}
	postDesignInput(t, h, "/design/queue/edit", edit, 409)
	postDesignInput(t, h, "/design/queue/cancel", designQueueBody(first.Chat, 99999, 0), 404)
}

func TestConsoleDesignQueuedConfirmation(t *testing.T) {
	t.Parallel()
	_, _, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "active"}, 200)
	for _, mode := range []string{"queue", "steer"} {
		body := map[string]any{"chat": first.Chat, "text": "초안삭제 r1", "mode": mode, "request_id": mode}
		got := postDesignInput(t, h, "/design/send", body, 200)
		again := postDesignInput(t, h, "/design/send", body, 200)
		if got.Turn != again.Turn || got.Input["delivery"] != map[string]string{"queue": "queued", "steer": "steer"}[mode] || got.Input["text"] != "초안삭제 r1" {
			t.Fatal(got, again)
		}
	}
}

func TestConsoleDesignAttachmentOnly(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	wakes := 0
	c.wakeSettings = func(string) { wakes++ }
	for _, body := range []any{
		map[string]any{"text": "  "},
		map[string]any{"attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte{0}}}},
		map[string]any{"attachments": []any{map[string]any{"name": "a.png", "mime": "image/png", "data": []byte("not png")}}},
		map[string]any{"text": "ok", "mode": "queue"},
		map[string]any{"text": "ok", "mode": "wrong", "request_id": "x"},
	} {
		postDesignInput(t, h, "/design/send", body, 400)
	}
	chats, err := s.DesignChats(context.Background())
	if err != nil || len(chats) != 0 || wakes != 0 {
		t.Fatal(chats, wakes, err)
	}
	contents := strings.Repeat("file only", 10000)
	body := map[string]any{"attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte(contents)}}}
	accepted := postDesignInput(t, h, "/design/send", body, 200)
	if accepted.Input["text"] != "" || wakes != 1 {
		t.Fatal(accepted, wakes)
	}
	files, err := s.DesignAttachments(context.Background(), accepted.Chat)
	if err != nil || len(files) != 1 || string(files[0].Data) != contents {
		t.Fatal(files, err)
	}
}

func TestConsoleDesignQueueModelSnapshot(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": 123456}, Capabilities: map[string]codex.ModelCapabilities{"chosen": {ReasoningEfforts: []string{"high", "ultra"}, ServiceTiers: []codex.ServiceTier{{ID: "actual-priority", Name: "Fast"}}}}}, nil
	}
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "first"}, 200)
	model := map[string]any{"provider": "codex", "model": "chosen", "effort": "ultra", "service_tier": "actual-priority", "context_tokens": 123456}
	input := map[string]any{"chat": first.Chat, "text": "snapshot", "mode": "queue", "request_id": "snap", "model": model, "attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte("fixed")}}}
	queued := postDesignInput(t, h, "/design/send", input, 200)
	if !reflect.DeepEqual(queued.Input["model"], map[string]any{"provider": "codex", "model": "chosen", "effort": "ultra", "service_tier": "actual-priority", "context_tokens": float64(123456)}) {
		t.Fatal(queued)
	}
	model["service_tier"] = "fast"
	input["request_id"] = "invalid-fast"
	postDesignInput(t, h, "/design/send", input, 400)
	model["service_tier"] = "actual-priority"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":{"provider":"codex","model":"changed","effort":"low","context_tokens":1000}}}`)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, errors.New("offline")
	}
	promoted := postDesignInput(t, h, "/design/queue/now", designQueueBody(first.Chat, queued.Turn, 0), 200)
	if !reflect.DeepEqual(promoted.Input["model"], queued.Input["model"]) {
		t.Fatal(promoted)
	}
	rows, err := s.DesignDeliveries(context.Background(), first.Chat)
	if err != nil || len(rows) != 2 || rows[1].Model == "" {
		t.Fatal(rows, err)
	}
	api := designRead(t, h, fmt.Sprintf("/api/design/%d", first.Chat))
	row := api["turns"].([]any)[1].(map[string]any)
	if row["delivery"] != "ready" || row["edit_version"] != float64(1) || !reflect.DeepEqual(row["model"], queued.Input["model"]) {
		t.Fatal(api)
	}
	files, err := s.DesignAttachments(context.Background(), first.Chat)
	if err != nil || len(files) != 1 || string(files[0].Data) != "fixed" {
		t.Fatal(files, err)
	}
	designAnswered(t, s, first.Turn, false)
	runDesignSnapshot(t, dir, s, queued)
}

func runDesignSnapshot(t *testing.T, dir string, s *store.Store, accepted designAccepted) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gitTest(t, dir, "init", "-b", "main")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "fixture")
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "fixture", remote)
	gitTest(t, dir, "push", "-u", "fixture", "main")
	repo, err := gitops.Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Discuss and reply. ", 300))
	writeDesignTools(t, roles)
	requests := make(chan codex.Request, 1)
	provider := tellScript(func(_ context.Context, req codex.Request) (codex.Response, error) {
		requests <- req
		return codex.Response{Provider: req.Provider, Model: req.Model, Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "answer", Arguments: `{"text":"snapshot answer"}`}}}, nil
	})
	role := engine.Role{Provider: "codex", Model: "changed", ContextTokens: 1000}
	ticks := make(chan struct{}, 16)
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: wakeClock{}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role, Designer: role}, ProjectPath: dir, Branch: "main", RoleContractsDir: roles, Logger: slog.New(slog.NewTextHandler(accountLogSink(func(data []byte) { t.Log(string(data)) }), nil)), Revision: func() string { return "" }, AfterTick: func() { ticks <- struct{}{} }})
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("engine did not stop")
		}
	}()
	for {
		awaitSignal(t, ticks)
		_, turns, err := s.DesignChat(ctx, accepted.Chat)
		if err != nil {
			t.Fatal(err)
		}
		if turns[1].Error != "" {
			t.Fatal(turns)
		}
		if turns[1].Answer == "snapshot answer" {
			break
		}
	}
	select {
	case req := <-requests:
		if req.Provider != "codex" || req.Model != "chosen" || req.Effort != "ultra" || req.ServiceTier != "actual-priority" || len(req.Fallback) != 0 || !strings.Contains(req.Items[0].Text, "fixed") {
			t.Fatal(req)
		}
	default:
		t.Fatal("no provider request")
	}
}

func TestConsoleDesignDefaultSnapshot(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":[{"provider":"codex","model":"chosen","effort":"ultra","service_tier":"actual-priority","context_tokens":123456},{"provider":"claude","model":"second","effort":"high","context_tokens":65432}]}}`)
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "first"}, 200)
	queued := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "default snapshot", "mode": "queue", "request_id": "default"}, 200)
	snapshot := queued.Input["model"].(map[string]any)
	if snapshot["context_tokens"] != float64(65432) || snapshot["service_tier"] != "actual-priority" {
		t.Fatal(snapshot)
	}
	targets := snapshot["fallback"].([]any)
	if len(targets) != 1 || targets[0].(map[string]any)["Model"] != "second" {
		t.Fatal(snapshot)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `not JSON`)
	promoted := postDesignInput(t, h, "/design/queue/now", designQueueBody(first.Chat, queued.Turn, 0), 200)
	if !reflect.DeepEqual(promoted.Input["model"], snapshot) {
		t.Fatal(promoted)
	}
}

func TestConsoleDesignColdCatalog(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, roles string
		windows     map[string]map[string]int
		want        string
	}{
		{"single", `{"provider":"codex","model":"cold-main","effort":"high"}`, map[string]map[string]int{"codex": {"cold-main": 240000}}, `{"provider":"codex","model":"cold-main","effort":"high","context_tokens":240000}`},
		{"chain", `[{"provider":"codex","model":"cold-main","effort":"high","service_tier":"priority"},{"provider":"codex","model":"cold-next","effort":"ultra"},{"provider":"xai","model":"cold-last","effort":"high"}]`, map[string]map[string]int{"codex": {"cold-main": 240000, "cold-next": 180000}, "xai": {"cold-last": 96000}}, `{"provider":"codex","model":"cold-main","effort":"high","service_tier":"priority","context_tokens":96000,"fallback":[{"Provider":"codex","Model":"cold-next","Effort":"ultra","ServiceTier":""},{"Provider":"xai","Model":"cold-last","Effort":"high","ServiceTier":""}]}`},
		{"fallback", `[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},{"provider":"claude","model":"cold-other","effort":"high"}]`, map[string]map[string]int{"claude": {"cold-other": 64000}}, `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":64000,"fallback":[{"Provider":"claude","Model":"cold-other","Effort":"high","ServiceTier":""}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			c.wakeSettings = func(string) {}
			writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":`+tc.roles+`}}`)
			if len(c.catalog) != 0 {
				t.Fatal("expected empty console cache", c.catalog)
			}
			calls := map[string]int{}
			c.models = func(_ context.Context, _, provider string) (consoleModelList, error) {
				calls[provider]++
				windows, ok := tc.windows[provider]
				if !ok {
					t.Errorf("unexpected provider %q", provider)
				}
				// Only windows: no model IDs or effort/tier capability metadata.
				return consoleModelList{Catalog: windows}, nil
			}
			first := postDesignInput(t, h, "/design/send", map[string]any{"text": "cold ordinary send"}, 200)
			snapshot := first.Input["model"].(map[string]any)
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(snapshot, want) {
				t.Fatal(snapshot, want)
			}
			for provider := range tc.windows {
				if calls[provider] != 1 {
					t.Fatal(calls)
				}
			}
			if len(calls) != len(tc.windows) {
				t.Fatal(calls)
			}
			_, turns, err := s.DesignChat(context.Background(), first.Chat)
			var saved map[string]any
			if err != nil || len(turns) != 1 {
				t.Fatal(turns, err)
			}
			if err := json.Unmarshal([]byte(turns[0].Model), &saved); err != nil || !reflect.DeepEqual(saved, snapshot) {
				t.Fatal(saved, snapshot, err)
			}
			body := map[string]any{"chat": first.Chat, "text": "cold retry", "mode": "queue", "request_id": "cold-retry"}
			queued := postDesignInput(t, h, "/design/send", body, 200)
			writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `not JSON`)
			c.catalog = nil
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				t.Error("original retry queried catalog")
				return consoleModelList{}, errors.New("offline")
			}
			again := postDesignInput(t, h, "/design/send", body, 200)
			if again.Chat != queued.Chat || again.Turn != queued.Turn || !reflect.DeepEqual(again.Input, queued.Input) {
				t.Fatal(queued, again)
			}
		})
	}
}

func TestConsoleDesignColdCatalogFailure(t *testing.T) {
	t.Parallel()
	for _, code := range []int{400, 500} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			wakes := 0
			c.wakeSettings = func(string) { wakes++ }
			writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":{"provider":"codex","model":"cold-main","effort":"high"}}}`)
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				if code == 500 {
					return consoleModelList{}, errors.New("catalog offline")
				}
				return consoleModelList{}, nil
			}
			body := map[string]any{"text": "retain input", "request_id": "cold-failed", "attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte("retained")}}}
			postDesignInput(t, h, "/design/send", body, code)
			chats, err := s.DesignChats(context.Background())
			if err != nil || len(chats) != 0 || wakes != 0 {
				t.Fatal(chats, wakes, err)
			}
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				return consoleModelList{Catalog: map[string]int{"cold-main": 240000}}, nil
			}
			got := postDesignInput(t, h, "/design/send", body, 200)
			if got.Input["model"].(map[string]any)["context_tokens"] != float64(240000) || wakes != 1 {
				t.Fatal(got, wakes)
			}
		})
	}
}

func TestConsoleDesignStoredSelection(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": 123456}, Capabilities: map[string]codex.ModelCapabilities{"chosen": {ReasoningEfforts: []string{"ultra"}, ServiceTiers: []codex.ServiceTier{{ID: "actual-priority"}}}}}, nil
	}
	model := map[string]any{"provider": "codex", "model": "chosen", "effort": "ultra", "service_tier": "actual-priority"}
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "saved choice", "model": model}, 200)
	designAnswered(t, s, first.Turn, false)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("stored choice queried current catalog")
		return consoleModelList{}, errors.New("offline")
	}
	next := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "same choice", "model": model}, 200)
	if !reflect.DeepEqual(first.Input["model"], next.Input["model"]) {
		t.Fatal(first, next)
	}
}

func TestConsoleDesignModelObject(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": 123456}, Capabilities: map[string]codex.ModelCapabilities{"chosen": {ReasoningEfforts: []string{"high"}}}}, nil
	}
	entry := `{"provider":"codex","model":"chosen","effort":"high"}`
	for _, raw := range []string{"[" + entry + "]", "[" + entry + `,{"provider":"claude","model":"second","effort":"high"}]`, "null", "[]"} {
		postDesignInput(t, h, "/design/send", map[string]any{"text": "bad snapshot", "model": json.RawMessage(raw), "attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte("not stored")}}}, 400)
		chats, err := s.DesignChats(context.Background())
		if err != nil || len(chats) != 0 {
			t.Fatal(chats, err)
		}
	}
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "first"}, 200)
	queued := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "queued", "mode": "queue", "request_id": "queued"}, 200)
	before, err := s.DesignDeliveries(context.Background(), first.Chat)
	if err != nil {
		t.Fatal(err)
	}
	edit := designQueueBody(first.Chat, queued.Turn, 0)
	edit["text"], edit["model"], edit["attachments"] = "changed", json.RawMessage("["+entry+"]"), []any{map[string]any{"name": "b.txt", "mime": "text/plain", "data": []byte("not stored")}}
	postDesignInput(t, h, "/design/queue/edit", edit, 400)
	after, err := s.DesignDeliveries(context.Background(), first.Chat)
	files, fileErr := s.DesignAttachments(context.Background(), first.Chat)
	if err != nil || fileErr != nil || !reflect.DeepEqual(before, after) || len(files) != 0 {
		t.Fatal(after, files, err, fileErr)
	}
}

func TestConsoleDesignUnconfirmedEffort(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": 123456}}, nil
	}
	model := map[string]any{"provider": "codex", "model": "chosen", "effort": "xhigh"}
	body := map[string]any{"text": "new effort selection", "model": model}
	for _, effort := range []string{"low", "medium", "high", "xhigh", "max", "ultra"} {
		model["effort"] = effort
		postDesignInput(t, h, "/design/send", body, 400)
	}
	model["effort"] = "xhigh"
	chats, err := s.DesignChats(context.Background())
	if err != nil || len(chats) != 0 {
		t.Fatal(chats, err)
	}
	// A configured upper selection remains usable without capability metadata.
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":{"provider":"codex","model":"chosen","effort":"xhigh","context_tokens":123456}}}`)
	first := postDesignInput(t, h, "/design/send", body, 200)
	designAnswered(t, s, first.Turn, false)
	// The accepted turn, not current roles or capabilities, retains this choice.
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{}`)
	body["chat"], body["text"] = first.Chat, "saved upper selection"
	next := postDesignInput(t, h, "/design/send", body, 200)
	if !reflect.DeepEqual(first.Input["model"], next.Input["model"]) {
		t.Fatal(first, next)
	}
}

func TestConsoleDesignDeleteRequestRetry(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("confirmation queried catalog")
		return consoleModelList{}, errors.New("offline")
	}
	chat := designProposed(t, s, issueSpec, "delete", "answered")
	body := map[string]any{"chat": chat, "text": " \n초안삭제 r1\t ", "request_id": "delete-1", "accepts_choices": true, "model": map[string]string{"provider": "invalid", "model": "offline", "effort": "invalid"}}
	first := postDesignInput(t, h, "/design/send", body, 200)
	again := postDesignInput(t, h, "/design/send", body, 200)
	if first.Chat != again.Chat || first.Turn != again.Turn || !reflect.DeepEqual(first.Input, again.Input) {
		t.Fatal(first, again)
	}
	s = designReopen(t, dir, s)
	h = designFresh(dir, s)
	again = postDesignInput(t, h, "/design/send", body, 200)
	if first.Turn != again.Turn || again.Input["delivery"] != "done" || again.Input["accepts_choices"] != true {
		t.Fatal(again)
	}
	for _, key := range []string{"text", "model", "accepts_choices"} {
		changed := map[string]any{}
		for k, v := range body {
			changed[k] = v
		}
		changed[key] = map[string]any{"text": "other input", "model": map[string]string{"provider": "codex", "model": "chosen", "effort": "high"}, "accepts_choices": false}[key]
		postDesignInput(t, h, "/design/send", changed, 409)
	}
	after, turns := designDecisionChat(t, s, chat)
	files, err := s.DesignAttachments(context.Background(), chat)
	if err != nil || after.Revision != 2 || len(after.Draft) != 0 || len(turns) != 2 || len(files) != 1 || turns[1].ID != first.Turn {
		t.Fatal(after, turns, files, err)
	}
}

func TestConsoleDesignInputProtection(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	for _, path := range []string{"/design/send", "/design/queue/edit", "/design/queue/cancel", "/design/queue/now", "/design/choice/answer"} {
		for _, header := range []string{"Host", "Origin", "Sec-Fetch-Site", "Content-Type"} {
			req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			code := 403
			switch header {
			case "Host":
				req.Host = "foreign.example"
			case "Origin":
				req.Header.Set(header, "https://foreign.example")
			case "Sec-Fetch-Site":
				req.Header.Set(header, "cross-site")
			case "Content-Type":
				req.Header.Set(header, "text/plain")
				code = 400
			}
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			designStatus(t, r, code, "")
		}
		designStatus(t, consolePost(h, path, `{"unknown":true}`), 400, "")
	}
}
