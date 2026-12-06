package main_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora-run"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type localTransport struct{ local *url.URL }

func (tr localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = tr.local.Scheme, tr.local.Host
	return http.DefaultTransport.RoundTrip(r)
}
func TestModelsCommand(t *testing.T) {
	home := testdir.Home(t)
	profileHome := filepath.Join(os.Getenv("USERPROFILE"), ".theora")
	for name, content := range map[string]string{
		"config/theora.json":       `{"roles":{"orchestrator":[{"provider":"codex","model":"planner","effort":"low"}],"implementer":[{"provider":"codex","model":"missing","effort":"low"},{"provider":"claude","model":"c","effort":"low"}],"reviewer":[{"provider":"codex","model":"g","effort":"high"},{"provider":"claude","model":"c","effort":"high"}]}}`,
		"secrets/codex-auth.json":  `{"provider":"codex","api_key":"codex"}`,
		"secrets/claude-auth.json": `{"provider":"claude","api_key":"claude"}`,
	} {
		base := home
		if strings.HasPrefix(name, "secrets/") {
			base = profileHome
		}
		path := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveModels(t.Context(), "claude", map[string]int{"c": 500}, time.Now()); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"data":[{"id":"planner","context_length":4000},{"id":"g","context_length":3000},{"id":"c","context_length":2000}]}`)
	}))
	defer server.Close()
	addr, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: localTransport{addr}}
	var out bytes.Buffer
	if err := cli.Command(t.Context(), []string{"models", "claude"}, client, &out); err != nil || strings.TrimSpace(out.String()) != "claude/c 500 → 2000" {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	if err := cli.Command(t.Context(), []string{"models"}, client, &out); err == nil {
		t.Fatal("missing model succeeded")
	}
	for _, want := range []string{"codex/missing 0 → 실패", "codex/g 0 → 3000", "codex/planner 0 → 4000", "claude/c 2000 → 2000"} {
		if strings.Count(out.String(), want) != 1 {
			t.Fatal(out.String())
		}
	}
	values, err := db.LoadModels(t.Context(), "codex")
	if err != nil || values["g"] != 3000 {
		t.Fatal(values, err)
	}
}
