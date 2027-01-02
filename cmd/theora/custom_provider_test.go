package main_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func localProvider(c *testConsole, base, format string) config.Target {
	c.t.Helper()
	local := config.CustomProvider{ID: "custom:local", Format: format, BaseURL: base}
	c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{local}}, 200)
	return config.Target{Provider: local.ID, Model: "chat"}
}

func TestCustomProviderSharedProfile(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	other, _ := testdir.Home(t)
	a := startConsole(t, home, profile, "")
	b := startConsole(t, other, profile, "")
	const base = "http://localhost/A/v1"
	id := localProvider(a, base, "responses").Provider
	for _, key := range []string{"first", "second"} {
		a.call("POST", "/api/accounts", map[string]string{"provider": id, "key": key}, 200)
	}
	order := []string{id + "~2", id}
	a.call("PUT", "/api/accounts/order", map[string]any{"group": id, "accounts": order}, 200)
	for _, def := range [][2]string{{"http://localhost/B/v1", "responses"}, {base, "chat_completions"}} {
		localProvider(b, def[0], def[1])
		var list struct {
			Accounts []struct {
				Account  string
				LoggedIn bool `json:"logged_in"`
			}
		}
		b.get("/api/accounts", &list)
		for _, item := range list.Accounts {
			if strings.HasPrefix(item.Account, id) {
				t.Fatalf("other endpoint's credential visible: %+v", item)
			}
		}
		b.call("DELETE", "/api/accounts/"+id, nil, 404)
		b.call("POST", "/api/accounts", map[string]string{"provider": id}, 200)
		b.get("/api/accounts", &list)
		if len(list.Accounts) == 0 || !list.Accounts[0].LoggedIn {
			t.Fatal(list)
		}
		key := list.Accounts[0].Account
		b.call("PUT", "/api/accounts/order", map[string]any{"group": id, "accounts": []string{key}}, 200)
		b.call("DELETE", "/api/accounts/"+key, nil, 200)
		b.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{}}, 200)
		a.get("/api/accounts", &list)
		for i, want := range order {
			if len(list.Accounts) <= i || list.Accounts[i].Account != want || !list.Accounts[i].LoggedIn {
				t.Fatalf("original accounts changed: %+v", list.Accounts)
			}
		}
	}
}

func TestCustomProviderCatalogScope(t *testing.T) {
	t.Parallel()
	for _, change := range []struct{ name, path, format string }{
		{"address", "/b/v1", "chat_completions"},
		{"format", "/a/v1", "responses"},
	} {
		t.Run(change.name, func(t *testing.T) {
			t.Parallel()
			home, profile := testdir.Home(t)
			other, _ := testdir.Home(t)
			var unavailable atomic.Bool
			server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected model request: %s", r.URL.Path)
				}
				if unavailable.Load() {
					http.Error(w, "offline", 503)
					return
				}
				io.WriteString(w, `{"data":[{"id":"old-chat","context_window":65536,"supported_reasoning_levels":[{"effort":"high"}]}]}`)
			})
			a := startConsole(t, home, profile, server)
			b := startConsole(t, other, profile, server)
			const base = "http://localhost:8081"
			for _, c := range []*testConsole{a, b} {
				localProvider(c, base+"/a/v1", "chat_completions")
			}
			account := map[string]string{"provider": "custom:local"}
			a.call("POST", "/api/accounts", account, 200)
			refresh := func(count int) {
				t.Helper()
				data := a.call("POST", usedModelsPath+"/refresh", nil, 200)
				var got usedChoices
				if err := json.Unmarshal(data, &got); err != nil || len(got.Models) != count || (got.Problems["custom:local"] != "") != unavailable.Load() {
					t.Fatalf("expected %d models: %s", count, data)
				}
				if count > 0 && (got.Models[0].Model != "old-chat" || !slices.Equal(got.Models[0].Efforts, []string{"high"}) || !bytes.Contains(data, []byte(`"context_window":65536`))) {
					t.Fatalf("missing catalog metadata: %s", data)
				}
				if count > 0 && (!bytes.Contains(data, []byte(`"host":"localhost:8081"`)) || bytes.Contains(data, []byte("/a/v1"))) {
					t.Fatalf("expected only the server host and port: %s", data)
				}
			}
			refresh(1)
			unavailable.Store(true)
			refresh(1)
			b.call("DELETE", "/api/accounts/custom:local", nil, 200)
			a.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{}}, 200)
			old := localProvider(a, base+change.path, change.format)
			a.call("POST", "/api/accounts", account, 200)
			refresh(0)
			if data := a.call("GET", "/api/models", nil, 200); bytes.Contains(data, []byte("old-chat")) {
				t.Fatalf("stale role model: %s", data)
			}
			old.Model, old.Effort = "old-chat", "high"
			a.call("POST", "/api/conversations", map[string]any{"project": projectRepo(t), "model": old, "text": "hello"}, 400)
		})
	}
}

func TestCustomProviderConversationAddress(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	started, release := make(chan bool, 1), make(chan bool)
	var redirected atomic.Int32
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000}]}`)
			return
		}
		if r.Host == "localhost:8081" {
			if q, err := testdir.ReadModelRequest(r); err == nil && testdir.ContainsText(q, "initial message") {
				testdir.WriteModelResponse(t, w, testdir.Text("original answer"))
				return
			}
			started <- true
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			accountResponses(t, w, r, false)
			return
		}
		redirected.Add(1)
		testdir.WriteModelResponse(t, w, testdir.Text("new address"))
	})
	c := startConsole(t, home, profile, server)
	model := localProvider(c, "http://localhost:8081/v1", "responses")
	account := map[string]string{"provider": model.Provider}
	c.call("POST", "/api/accounts", account, 200)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "title.txt"), accountBook)
	events := c.events(t.Context(), "")
	completed := c.createWithModel(repo, "initial message", "full", model)
	c.waitReply(events, completed, "original answer")
	path := c.createListedConversation(repo, "read title.txt", "full", model)
	receive(t, started, events, "original model request")
	c.call("DELETE", "/api/accounts/"+model.Provider, nil, 200)
	c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{}}, 200)
	localProvider(c, "http://localhost:8082/v1", "responses")
	c.call("POST", "/api/accounts", account, 200)
	c.listChatModels()
	close(release)
	waitConsole(t, events, "conversation stopped", func() bool {
		var view struct{ Status, Error string }
		c.get(path, &view)
		if redirected.Load() > 0 {
			t.Fatal("tool result sent to another address")
		}
		return view.Status == "error" && strings.Contains(view.Error, "다시")
	})
	c.stop()
	c = startConsole(t, home, profile, server)
	// A new conversation begins at the address that there is now. What was said to the other one goes nowhere by itself.
	var defaults struct{ Model *config.ChatTarget }
	c.get("/api/conversations/defaults", &defaults)
	if m := defaults.Model; m == nil || m.Model != "chat" || m.Endpoint == "" || m.Endpoint == c.view(completed).Model.Endpoint {
		t.Fatalf("first model at the new address: %+v", m)
	}
	for _, old := range []string{path, completed} {
		if !bytes.Contains(c.call("POST", old+"/messages", map[string]string{"text": "next"}, 400), []byte("다시")) {
			t.Fatal("missing re-selection notice")
		}
	}
	c.call("PUT", path+"/model", model, 200)
	events = c.events(t.Context(), "")
	c.sendMessage(path, "send")
	c.waitReply(events, path, "new address")
	if redirected.Load() != 1 {
		t.Fatal(redirected.Load())
	}
}

func TestCustomProviderMeasurementScope(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000}]}`)
			return
		}
		q, err := testdir.ReadModelRequest(r)
		if err != nil {
			t.Error(err)
		}
		want := ""
		if r.URL.Path == "/a/v1/responses" {
			want = "medium"
		}
		if q.Effort != want {
			http.Error(w, "unsupported effort", 400)
			return
		}
		testdir.WriteModelResponse(t, w, testdir.Text("reply from "+r.URL.Path))
	})
	c := startConsole(t, home, profile, server)
	const base = "http://localhost:8081"
	target := localProvider(c, base+"/a/v1", "responses")
	login := func() {
		c.call("POST", "/api/accounts", map[string]string{"provider": target.Provider}, 200)
	}
	check := func(want []string) {
		t.Helper()
		data := c.call("POST", "/api/models/used/refresh", nil, 200)
		var got usedChoices
		if err := json.Unmarshal(data, &got); err != nil || len(got.Models) != 1 {
			t.Fatalf("model list: %s", data)
		}
		if levels := got.Models[0].Efforts; !slices.Equal(levels, want) || (levels == nil) != (want == nil) {
			t.Fatalf("want efforts %#v: %s", want, data)
		}
	}
	login()
	medium := target
	medium.Effort = "medium"
	events := c.events(t.Context(), "")
	repo := projectRepo(t)
	path := c.createWithModel(repo, "measure", "full", medium)
	c.waitReply(events, path, "reply from /a/v1/responses")
	check([]string{"medium"})
	c.call("DELETE", "/api/accounts/"+target.Provider, nil, 200)
	login()
	check([]string{"medium"})
	c.call("DELETE", "/api/accounts/"+target.Provider+"~2", nil, 200)
	localProvider(c, base+"/a/v1", "chat_completions")
	login()
	check(nil)
	c.call("DELETE", "/api/accounts/"+target.Provider+"~3", nil, 200)
	localProvider(c, base+"/a/v1", "responses")
	login()
	path = c.createWithModel(repo, "measure again", "full", medium)
	c.waitReply(events, path, "reply from /a/v1/responses")
	check([]string{"medium"})
	c.call("DELETE", "/api/accounts/"+target.Provider+"~4", nil, 200)
	c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{}}, 200)
	localProvider(c, base+"/b/v1", "responses")
	login()
	check(nil)
	roles := config.Roles{Reader: []config.Target{target}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	path = c.createListedConversation(repo, "default", "full", target)
	c.waitReply(events, path, "reply from /b/v1/responses")
	path = c.createListedConversation(repo, "test medium", "full", medium)
	waitConsole(t, events, "unsupported level", func() bool {
		var view struct{ Status string }
		c.get(path, &view)
		return view.Status == "error"
	})
	check([]string{""})
}

func TestCustomProviderMeasuredDefault(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	var probes atomic.Int32
	reply := testdir.ModelHandler(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		return testdir.Text("effort:" + q.Effort), nil
	})
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if q, err := testdir.ReadModelRequest(r); err == nil && testdir.IsProbe(q) {
				probes.Add(1)
			}
		}
		reply(w, r)
	})
	c := startConsole(t, home, profile, server)
	target := localProvider(c, "http://localhost:8081/v1", "responses")
	c.call("POST", "/api/accounts", map[string]string{"provider": target.Provider}, 200)
	events := c.events(t.Context(), "")
	repo := projectRepo(t)
	path := c.createWithModel(repo, "default", "full", target)
	c.waitReply(events, path, "effort:")
	roles := config.Roles{Reader: []config.Target{target}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	medium := target
	medium.Effort = "medium"
	other := c.createListedConversation(repo, "probe", "full", medium)
	c.waitReply(events, other, "effort:medium")
	var settings struct {
		Problems map[string]map[string]string `json:"target_problems"`
	}
	c.get("/api/settings/roles", &settings)
	if probes.Load() != 6 || len(settings.Problems["reader"]) > 0 {
		t.Fatalf("probes=%d problems=%v", probes.Load(), settings.Problems)
	}
	var choices struct {
		Models []struct {
			Model   string
			Efforts []string
		}
	}
	c.get("/api/models/used", &choices)
	if len(choices.Models) == 0 || choices.Models[0].Model != "chat" || !slices.Contains(choices.Models[0].Efforts, "") || !slices.Contains(choices.Models[0].Efforts, "medium") {
		t.Fatal(choices)
	}
	roles.Reviewer = []config.Target{target}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	fresh := c.createListedConversation(repo, "default again", "full", target)
	c.waitReply(events, fresh, "effort:")
}
