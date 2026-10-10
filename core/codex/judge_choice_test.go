package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJudgeChoiceAnswer(t *testing.T) {
	key := "test-secret-key"
	options := map[string]string{"stale_state": "When. Don't.", "none": "None of the listed failure modes fits this finding"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		var body struct {
			State     string                  `json:"state"`
			Model     string                  `json:"model"`
			Questions map[string]noulQuestion `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		q := body.Questions["type"]
		if body.State != "# Review finding\nx" || body.Model != "jev-test" || len(body.Questions) != 1 || q.Type != "choice" ||
			q.Instructions != "Which?" || len(q.Criteria) != 2 || q.Criteria["none"] != options["none"] {
			t.Errorf("body: %+v", body)
		}
		_, _ = w.Write([]byte(`{"answers":{"type":{"choice":"stale_state","probabilities":{"stale_state":0.83,"none":0.17}}},"usage":{"input_tokens":12}}`))
	}))
	defer server.Close()
	j := Judge{Model: "jev-test", Key: key, URL: server.URL, HTTP: server.Client()}
	q := JudgeChoice{ID: "type", Instructions: "Which?", Options: options}
	choice, p, usage, err := j.Choice(context.Background(), "# Review finding\nx", q)
	if err != nil || choice != "stale_state" || p != 0.83 || usage.Requests != 1 || usage.InputTokens != 12 {
		t.Fatalf("choice=%q p=%v usage=%+v err=%v", choice, p, usage, err)
	}
	for _, body := range []string{
		`{"answers":{"type":{"choice":"other","probabilities":{"other":0.9}}}}`,
		`{"answers":{"type":{"probabilities":{"none":0.9}}}}`,
		`{"answers":{}}`,
		`{"answers":{"type":{"choice":"none","probabilities":{"stale_state":0.9}}}}`,
		`{"answers":{"type":{"choice":"none","probabilities":{"none":1.5}}}}`,
		`not json ` + key,
	} {
		bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		j.URL = bad.URL
		_, _, _, err := j.Choice(context.Background(), "state", q)
		bad.Close()
		if err == nil || strings.Contains(err.Error(), key) {
			t.Fatalf("body %s: unsafe/missing error: %v", body, err)
		}
	}
}
