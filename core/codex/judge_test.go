package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestJudgeNoulBatches(t *testing.T) {
	key := "test-secret-key"
	sizes := []int{}
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Errorf("request: %s, auth %q", r.Method, r.Header.Get("Authorization"))
		}
		var body struct {
			State     string                  `json:"state"`
			Model     string                  `json:"model"`
			Questions map[string]noulQuestion `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.State != "task state" || body.Model != "jev-test" {
			t.Errorf("body: %+v", body)
		}
		mu.Lock()
		sizes = append(sizes, len(body.Questions))
		mu.Unlock()
		answers := map[string]any{}
		for id, q := range body.Questions {
			if q.Type != "noul" || q.Instructions != "read it" || q.Criteria["true"] != "yes" || q.Criteria["false"] != "no" {
				t.Errorf("question: %+v", q)
			}
			answers[id] = map[string]float64{"noul": .75}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": 10}})
	}))
	defer server.Close()
	qs := []JudgeQuestion{}
	for i := 0; i < 95; i++ {
		qs = append(qs, JudgeQuestion{fmt.Sprint(i), "read it", "yes", "no"})
	}
	j := Judge{Model: "jev-test", Key: key, URL: server.URL, HTTP: server.Client()}
	answers, usage, err := j.Nouls(context.Background(), "task state", qs)
	mu.Lock()
	defer mu.Unlock()
	sort.Ints(sizes)
	if err != nil || len(answers) != 95 || usage.Requests != 3 || usage.InputTokens != 30 || !reflect.DeepEqual(sizes, []int{15, 40, 40}) {
		t.Fatalf("answers=%d usage=%+v sizes=%v err=%v", len(answers), usage, sizes, err)
	}
	for _, value := range answers {
		if value != .75 {
			t.Fatal(value)
		}
	}
	checkJudgeErrors(t, j, key, qs)
}

// checkJudgeErrors covers non-2xx statuses, which keep their code, and bad answers.
func checkJudgeErrors(t *testing.T, j Judge, key string, qs []JudgeQuestion) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{401, key + strings.Repeat("x", 400)}, {422, `invalid`}, {200, `{"answers":{}}`}, {200, `not json`}, {200, `{"answers":{"0":{"noul":2}}}`},
	} {
		bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		j.URL = bad.URL
		_, _, err := j.Nouls(context.Background(), "state", qs[:1])
		bad.Close()
		if err == nil || strings.Contains(err.Error(), key) || len(err.Error()) > 260 {
			t.Fatalf("unsafe/missing error: %v", err)
		}
		var status *JudgeStatusError
		if errors.As(err, &status) != (tc.status != 200) || tc.status != 200 && status.Status != tc.status {
			t.Fatalf("status of %d: %v", tc.status, err)
		}
	}
}
