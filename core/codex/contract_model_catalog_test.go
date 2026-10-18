package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestModelCatalog(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"CatalogCapabilities", checkCatalogCapabilities},
		{"ListedModelCapabilities", checkListedModelCapabilities},
		{"CatalogCapabilitiesFailure", checkCatalogCapabilitiesFailure},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCatalogCapabilities(t *testing.T) {
	body := `{"models":[
		{"slug":"old","max_context_window":872000,"supported_reasoning_levels":[{"effort":"high"},{"effort":"low"},{"effort":"medium"},{"effort":"xhigh"}]},
		{"slug":"new","max_context_window":1050000,"supported_reasoning_levels":[{"effort":"ultra"},{"effort":"max"},{"effort":"high"},{"effort":"high"},{"effort":"invented"}],"service_tiers":[{"id":"priority","name":"Fast","description":"Increased usage"},{"id":"priority","name":"Duplicate"},{"id":""}]},
		{"slug":"empty","supported_reasoning_levels":[],"service_tiers":[]},
		{"slug":"unknown-max-ultra-fast","max_context_window":123},
		{"slug":"null","supported_reasoning_levels":null,"service_tiers":null},
		{"slug":"bad-metadata","max_context_window":456,"supported_reasoning_levels":"private-token","service_tiers":{}},
		{"slug":"old","max_context_window":0,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"}]}
	]}`
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing bearer")
		}
		w.Write([]byte(body))
	}))
	defer server.Close()
	client := NewClient(quotaAuth(t, "codex"), Options{CatalogURL: server.URL})
	models, err := client.CatalogModels(context.Background())
	if err != nil || requests != 1 {
		t.Fatal(models, requests, err)
	}
	if !reflect.DeepEqual(models["old"].ReasoningEfforts, []string{"low", "medium", "high", "xhigh"}) || models["old"].ContextTokens != 872000 {
		t.Fatal(models["old"])
	}
	want := CatalogModel{1050000, ModelCapabilities{[]string{"high", "max", "ultra"}, []ServiceTier{{ID: "priority", Name: "Fast", Description: "Increased usage"}}}}
	if !reflect.DeepEqual(models["new"], want) {
		t.Fatal(models["new"])
	}
	if !reflect.DeepEqual(models["empty"].ModelCapabilities, ModelCapabilities{[]string{}, []ServiceTier{}}) {
		t.Fatal("empty lists became unknown", models["empty"])
	}
	for _, id := range []string{"unknown-max-ultra-fast", "null", "bad-metadata"} {
		if !reflect.DeepEqual(models[id].ModelCapabilities, ModelCapabilities{}) {
			t.Fatal("unconfirmed support exposed", id, models[id])
		}
	}
	windows, err := client.Catalog(context.Background())
	if err != nil || requests != 2 || !reflect.DeepEqual(windows, map[string]int{"old": 872000, "new": 1050000, "unknown-max-ultra-fast": 123, "bad-metadata": 456}) {
		t.Fatal("context results changed", windows, requests, err)
	}
	for id, wantJSON := range map[string]string{"empty": `{"reasoning_efforts":[],"service_tiers":[]}`, "null": `{"reasoning_efforts":null,"service_tiers":null}`} {
		data, err := json.Marshal(models[id].ModelCapabilities)
		if err != nil || string(data) != wantJSON {
			t.Fatal(string(data), err)
		}
	}
}

func checkListedModelCapabilities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"known","context_length":99,"max_input_tokens":123,"supported_reasoning_levels":[{"effort":"max"},{"effort":"low"}],"service_tiers":[{"id":"actual-tier","name":"Fast"}]},{"id":"unknown-max-ultra-fast","context_length":456},{"id":"empty","supported_reasoning_levels":[],"service_tiers":[]}]}`))
	}))
	defer server.Close()
	for _, provider := range []string{"claude", "xai"} {
		t.Run(provider, func(t *testing.T) {
			client := NewClient(quotaAuth(t, provider), Options{ModelsURL: server.URL})
			models, err := client.ListedModels(context.Background())
			if err != nil || len(models) != 3 || models["known"].ContextTokens != 123 {
				t.Fatal(models, err)
			}
			if !reflect.DeepEqual(models["known"].ReasoningEfforts, []string{"low", "max"}) || !reflect.DeepEqual(models["known"].ServiceTiers, []ServiceTier{{ID: "actual-tier", Name: "Fast"}}) {
				t.Fatal(models["known"])
			}
			if models["unknown-max-ultra-fast"].ReasoningEfforts != nil || models["unknown-max-ultra-fast"].ServiceTiers != nil || models["empty"].ReasoningEfforts == nil || models["empty"].ServiceTiers == nil {
				t.Fatal(models)
			}
			windows, err := client.ModelWindows(context.Background())
			if err != nil || !reflect.DeepEqual(windows, map[string]int{"known": 123, "unknown-max-ultra-fast": 456, "empty": 0}) {
				t.Fatal(windows, err)
			}
		})
	}
}

func checkCatalogCapabilitiesFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"http", `private-token`, 500},
		{"json", `{"models":[`, 200},
		{"context", `{"models":[{"slug":"m","max_context_window":"private-token"}]}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			auth := quotaAuth(t, "codex")
			auth.AccessToken = "private-token"
			models, err := NewClient(auth, Options{CatalogURL: server.URL, NoRefresh: true}).CatalogModels(context.Background())
			if models != nil || err == nil || strings.Contains(err.Error(), "private-token") {
				t.Fatal(models, err)
			}
		})
	}
}
