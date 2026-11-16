package codex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestJudgeRequests(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"JudgeGoogleRequests", checkJudgeGoogleRequests},
		{"JudgeGoogleAnswers", checkJudgeGoogleAnswers},
		{"JudgeGoogleInput", checkJudgeGoogleInput},
		{"JudgeCredentialRedirect", checkJudgeCredentialRedirect},
		{"JudgeNoulBatches", checkJudgeNoulBatches},
		{"NoulsConcurrentBatches", checkNoulsConcurrentBatches},
		{"JudgeImageRequest", checkJudgeImageRequest},
		{"JudgeWithoutImages", checkJudgeWithoutImages},
		{"ReportedUsage", checkJudgeReportedUsage},
		{"JudgeImageValidation", checkJudgeImageValidation},
		{"BatchRequests", checkJudgeBatchRequests},
		{"BatchAnswers", checkJudgeBatchAnswers},
		{"SentAuthRevision", checkJudgeSentAuthRevision},
		{"LateAuthRevision", checkJudgeLateAuthRevision},
		{"ResponseAuthRevision", checkResponseAuthRevision},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkJudgeGoogleRequests(t *testing.T) {
	for _, count := range []int{41, 1000, 1001} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			var mu sync.Mutex
			sizes := []int{}
			key := "google-test-key"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1beta/decisions" || r.Header.Get("x-goog-api-key") != key || r.Header.Get("Authorization") != "" {
					t.Error("incorrect Google endpoint or authentication")
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if len(body) != 3 || string(body["model"]) != `"gemini-decision-1"` || string(body["input"]) != `"task state"` {
					t.Errorf("Google request fields: %s", body)
				}
				var questions map[string]map[string]any
				if err := json.Unmarshal(body["questions"], &questions); err != nil {
					t.Error(err)
				}
				mu.Lock()
				sizes = append(sizes, len(questions))
				mu.Unlock()
				answers := map[string]any{}
				for i := range len(questions) {
					id := fmt.Sprintf("q%d", i)
					q := questions[id]
					want := map[string]any{"type": "noul", "instructions": "read it", "criteria": map[string]any{"true_description": "yes", "false_description": "no"}}
					if !reflect.DeepEqual(q, want) {
						t.Errorf("Google question %s: %v", id, q)
					}
					answers[id] = map[string]float64{"noul": float64(i+1) / 1001}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"total_input_tokens": 17, "output_tokens": 99}})
			}))
			defer server.Close()
			qs := make([]JudgeQuestion, count)
			for i := range qs {
				qs[i] = JudgeQuestion{fmt.Sprintf("core/file%d.go", i), "read it", "yes", "no"}
			}
			j := Judge{Google: true, Model: "gemini-decision-1", Key: key, URL: server.URL + "/v1beta/decisions", HTTP: server.Client()}
			answers, usage, err := j.Nouls(t.Context(), "task state", qs)
			mu.Lock()
			defer mu.Unlock()
			sort.Ints(sizes)
			wantSizes := []int{count}
			if count > 1000 {
				wantSizes = []int{1, 1000}
			}
			if err != nil || len(answers) != count || len(usage) != len(wantSizes) || ReportedInput(usage) != 17*len(wantSizes) || !reflect.DeepEqual(sizes, wantSizes) {
				t.Fatalf("Google answers=%d usage=%+v sizes=%v err=%v", len(answers), usage, sizes, err)
			}
			for _, request := range usage {
				if request != (RequestUsage{Model: j.Model, Usage: Usage{Input: 17, Known: UsageKnown{Input: true}}}) {
					t.Fatalf("Google request usage: %+v", request)
				}
			}
			for i, q := range qs {
				if answers[q.ID] != float64(i%1000+1)/1001 {
					t.Errorf("answer not restored to original ID %q", q.ID)
				}
			}
		})
	}
}

func checkJudgeGoogleAnswers(t *testing.T) {
	key := "google-secret-key"
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"missing", `{"answers":{},"usage":{"total_input_tokens":5}}`, 200},
		{"null", `{"answers":{"q0":{"noul":null}},"usage":{"total_input_tokens":5}}`, 200},
		{"low", `{"answers":{"q0":{"noul":-0.1}},"usage":{"total_input_tokens":5}}`, 200},
		{"high", `{"answers":{"q0":{"noul":1.1}},"usage":{"total_input_tokens":5}}`, 200},
		{"invalid", `not json ` + key, 200},
		{"unauthorized", key, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			j := Judge{Google: true, Key: key, URL: server.URL, HTTP: server.Client()}
			answers, usage, err := j.Nouls(t.Context(), "state", []JudgeQuestion{{ID: "core/file.go"}})
			if err == nil || strings.Contains(err.Error(), key) || answers != nil {
				t.Fatal("missing or unsafe Google error")
			}
			if tc.name != "invalid" && tc.status == 200 && (len(usage) != 1 || usage[0] != (RequestUsage{Model: j.Model, Usage: Usage{Input: 5, Known: UsageKnown{Input: true}}, Failed: true}) || !strings.Contains(err.Error(), "missing or invalid answer")) {
				t.Fatalf("invalid answer lost usage or shared validation: %+v %v", usage, err)
			}
			var status *JudgeStatusError
			if errors.As(err, &status) != (tc.status != 200) || tc.status != 200 && status.Status != tc.status {
				t.Fatalf("incorrect Google status: %v", err)
			}
		})
	}
}

func checkJudgeGoogleInput(t *testing.T) {
	sent := make(chan struct{}, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent <- struct{}{}
		w.WriteHeader(500)
	}))
	defer server.Close()
	for _, tc := range []struct {
		state  any
		images map[string]JudgeImage
	}{
		{map[string]string{"state": "text"}, nil},
		{nil, nil},
		{"state", map[string]JudgeImage{"shot": {Format: "png", Data: []byte("png")}}},
	} {
		j := Judge{Google: true, URL: server.URL, HTTP: server.Client()}
		_, usage, err := j.NoulsImages(t.Context(), tc.state, tc.images, []JudgeQuestion{{ID: "q"}})
		if err == nil || len(usage) != 0 || !strings.Contains(err.Error(), "string input without images") {
			t.Fatalf("Google accepted unsupported input: %+v %v", usage, err)
		}
	}
	if len(sent) != 0 {
		t.Fatal("Google sent unsupported input")
	}
}

func checkJudgeCredentialRedirect(t *testing.T) {
	for _, google := range []bool{false, true} {
		t.Run(fmt.Sprint(google), func(t *testing.T) {
			forwarded := make(chan struct{}, 1)
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				forwarded <- struct{}{}
				_, _ = io.WriteString(w, `{"answers":{"q0":{"noul":0.5}}}`)
			}))
			defer destination.Close()
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
			}))
			defer origin.Close()
			redirectCalled := false
			client := origin.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { redirectCalled = true; return nil }
			j := Judge{Google: google, Key: "redirect-secret", URL: origin.URL, HTTP: client}
			_, _, err := j.Nouls(t.Context(), "state", []JudgeQuestion{{ID: "q"}})
			var status *JudgeStatusError
			if !errors.As(err, &status) || status.Status != http.StatusTemporaryRedirect || len(forwarded) != 0 || redirectCalled {
				t.Fatalf("credential redirect followed: %v", err)
			}
			_ = client.CheckRedirect(nil, nil)
			if !redirectCalled {
				t.Fatal("injected client redirect policy was mutated")
			}
		})
	}
}

func checkResponseAuthRevision(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result Response
		err    error
		want   bool
	}{
		{"success", Response{Status: "completed"}, nil, false},
		{"request rejection", Response{Status: "failed", ErrorCode: "unknown"}, nil, false},
		{"credential rejection", Response{Status: "failed", ErrorCode: "usage_not_included"}, nil, true},
		{"observer failure", Response{}, &ErrStreamObserver{Cause: errors.New("sink closed")}, false},
		{"retry limit", Response{}, ErrProviderUnavailable, false},
		{"canceled", Response{}, context.Canceled, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := quotaAuth(t, "codex")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
			defer srv.Close()
			client := NewClient(auth, Options{URL: srv.URL, Decode: func(io.Reader, StreamObserver) (Response, error) { return tc.result, tc.err }})
			got, err := client.Complete(t.Context(), Request{Model: "fixture"})
			want := tc.result
			if tc.want {
				want.AuthRevision = auth.Revision()
			}
			if !reflect.DeepEqual(got, want) || !errors.Is(err, tc.err) {
				t.Fatalf("response %+v want %+v error %v want %v", got, want, err, tc.err)
			}
		})
	}
}

func checkTokenExchangeErrorCode(t *testing.T) {
	for _, code := range []string{"invalid_grant", "invalid-grant", "UPPER", strings.Repeat("a", 65), ""} {
		t.Run(code, func(t *testing.T) {
			a := quotaAuth(t, "codex")
			want := a.Revision()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(400)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": "private description test-refresh test-access", "refresh_token": "test-refresh"})
			}))
			defer srv.Close()
			err := a.Refresh(context.Background(), NewClient(a, Options{TokenURL: srv.URL}))
			var rejected *ErrProviderRejected
			if !errors.As(err, &rejected) || rejected.Status != 400 || rejected.AuthRevision != want {
				t.Fatalf("missing exchange identity: %v", err)
			}
			body := "token exchange rejected; run theora login"
			if code == "invalid_grant" {
				body = "token exchange rejected (invalid_grant); run theora login"
			}
			if rejected.Body != body {
				t.Fatalf("unsafe OAuth error: %q", rejected.Body)
			}
		})
	}
}

func checkJudgeSentAuthRevision(t *testing.T) {
	for _, tc := range []struct {
		name       string
		expired    bool
		apiKey     bool
		tokenFails bool
		models     int
	}{
		{"before_model_refresh", true, false, false, 1},
		{"first_401_refresh", false, false, false, 2},
		{"api_key", false, true, false, 1},
		{"token_exchange_401", true, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
			auth := &Auth{Provider: "codex", AccessToken: "old-access", RefreshToken: "refresh", AccountID: "account", ExpiresAt: now.Add(time.Hour), path: filepath.Join(t.TempDir(), "auth.json")}
			if tc.expired {
				auth.ExpiresAt = now
			}
			if tc.apiKey {
				auth.Provider, auth.APIKey, auth.AccessToken = "coral", "judge-secret-key", ""
			}
			if err := saveAuth(auth); err != nil {
				t.Fatal(err)
			}
			models, tokens := 0, 0
			last := ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokens++
					if tc.tokenFails {
						w.WriteHeader(401)
						return
					}
					fmt.Fprint(w, `{"access_token":"new-access","expires_in":3600}`)
					return
				}
				models++
				last = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				w.WriteHeader(401)
				fmt.Fprint(w, "model rejected "+last)
			}))
			defer server.Close()
			client := NewClient(auth, Options{URL: server.URL + "/model", TokenURL: server.URL + "/token", Now: func() time.Time { return now }})
			_, err := client.Complete(context.Background(), Request{Model: "judge"})
			want := ""
			if tc.apiKey {
				want = fmt.Sprintf("%x", sha256.Sum256([]byte("judge-secret-key\x00\x00refresh")))
			} else if tc.tokenFails {
				want = fmt.Sprintf("%x", sha256.Sum256([]byte("\x00old-access\x00refresh")))
			} else {
				want = fmt.Sprintf("%x", sha256.Sum256([]byte("\x00new-access\x00refresh")))
			}
			assertJudgeAuthRevision(t, err, want)
			wantLast, wantTokens := "new-access", 1
			if tc.apiKey {
				wantLast, wantTokens = "judge-secret-key", 0
			} else if tc.tokenFails {
				wantLast = ""
			}
			if models != tc.models || tokens != wantTokens || last != wantLast {
				t.Fatalf("model calls=%d token calls=%d last credential matched=%v", models, tokens, last == wantLast)
			}
		})
	}
}

func checkJudgeLateAuthRevision(t *testing.T) {
	ctx, cancel := authTestContext(t)
	defer cancel()
	auth := &Auth{Provider: "coral", APIKey: "old-judge-secret-key", path: filepath.Join(t.TempDir(), "auth.json")}
	if err := saveAuth(auth); err != nil {
		t.Fatal(err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer old-judge-secret-key" {
			t.Error("unexpected sent credential")
		}
		close(arrived)
		select {
		case <-release:
		case <-ctx.Done():
			return
		}
		w.WriteHeader(401)
	}))
	defer server.Close()
	defer cancel()
	client := NewClient(auth, Options{URL: server.URL})
	done := make(chan error, 1)
	go func() {
		_, err := client.Complete(ctx, Request{Model: "judge"})
		done <- err
	}()
	awaitAuthStep(t, ctx, arrived, done)
	if err := saveAuth(&Auth{Provider: "coral", APIKey: "new-judge-secret-key", path: auth.path}); err != nil {
		t.Fatal(err)
	}
	if err := auth.Reload(); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-done:
		want := fmt.Sprintf("%x", sha256.Sum256([]byte("old-judge-secret-key\x00\x00")))
		assertJudgeAuthRevision(t, err, want)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func assertJudgeAuthRevision(t *testing.T, err error, want string) {
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Status != 401 {
		t.Fatalf("want provider 401, got %v", err)
	}
	if rejected.AuthRevision != want {
		t.Fatalf("sent credential hash=%q want=%q", rejected.AuthRevision, want)
	}
	raw, marshalErr := json.Marshal(rejected)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if strings.Contains(string(raw), "AuthRevision") || want != "" && (strings.Contains(err.Error(), want) || strings.Contains(string(raw), want)) {
		t.Fatal("internal credential hash leaked")
	}
	for _, secret := range []string{"old-access", "new-access", "judge-secret-key"} {
		if strings.Contains(err.Error(), secret) || strings.Contains(string(raw), secret) {
			t.Fatal("credential leaked")
		}
	}
}

func checkJudgeBatchRequests(t *testing.T) {
	ctx, cancel := authTestContext(t)
	defer cancel()
	arrivals := make(chan batchArrival, 5)
	active := make(chan struct{}, 4)
	j := Judge{Batch: func(ctx context.Context, state any, images map[string]JudgeImage, qs []JudgeQuestion) ([]byte, []RequestUsage, error) {
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			t.Error("more than four concurrent batches")
		}
		if state != "state" || string(images["shot"].Data) != "png" || len(qs) != 40 {
			t.Errorf("batch input: %v %v %d", state, images, len(qs))
		}
		id, _ := strconv.Atoi(qs[0].ID)
		a := batchArrival{id: id / 40, release: make(chan int, 1), written: make(chan struct{})}
		arrivals <- a
		select {
		case <-a.release:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		answers := map[string]float64{}
		for _, q := range qs {
			n, _ := strconv.Atoi(q.ID)
			answers[q.ID] = float64(n) / 200
		}
		data, err := json.Marshal(answers)
		close(a.written)
		return data, []RequestUsage{{Model: fmt.Sprint(a.id), Usage: Usage{Input: a.id + 1, Output: 2 * (a.id + 1), Known: UsageKnown{Input: true, Output: true}}}}, err
	}}
	qs := make([]JudgeQuestion, 200)
	for i := range qs {
		qs[i] = JudgeQuestion{ID: fmt.Sprint(i)}
	}
	done := make(chan batchResult, 1)
	go func() {
		a, u, err := j.NoulsImages(ctx, "state", map[string]JudgeImage{"shot": {Format: "png", Data: []byte("png")}}, qs)
		done <- batchResult{a, u, err}
	}()
	first := make([]batchArrival, 4)
	for i := range first {
		first[i] = takeBatch(t, ctx, arrivals)
	}
	writeBatch(t, ctx, first[3])
	writeBatch(t, ctx, takeBatch(t, ctx, arrivals))
	for i := 2; i >= 0; i-- {
		writeBatch(t, ctx, first[i])
	}
	r := takeBatchResult(t, ctx, done)
	if r.err != nil || len(r.usage) != 5 || ReportedInput(r.usage) != 15 || len(r.answers) != 200 {
		t.Fatalf("batch result: %+v", r)
	}
	for _, request := range r.usage {
		id, err := strconv.Atoi(request.Model)
		if err != nil || request.Usage != (Usage{Input: id + 1, Output: 2 * (id + 1), Known: UsageKnown{Input: true, Output: true}}) || request.Failed {
			t.Fatalf("batch usage changed: %+v", request)
		}
	}
	for i := range qs {
		if r.answers[fmt.Sprint(i)] != float64(i)/200 {
			t.Fatalf("ID %d merged incorrectly", i)
		}
	}
}

func checkJudgeBatchAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		err        error
		valid      bool
	}{
		{"valid", `{"q":0.75}`, nil, true},
		{"unknown", `{"q":0.75}`, nil, true},
		{"missing", `{}`, nil, false},
		{"null", `{"q":null}`, nil, false},
		{"not_number", `{"q":"0.5"}`, nil, false},
		{"outside", `{"q":-0.1}`, nil, false},
		{"malformed", `{"q":`, nil, false},
		{"failed", ``, errors.New("provider failed"), false},
		{"no response", ``, errors.New("no model response"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spent := Usage{Input: 17, Output: 13, Known: UsageKnown{Input: tc.name != "unknown"}}
			want := []RequestUsage{{Model: "fixture", Usage: spent, Failed: tc.err != nil}}
			if tc.name == "no response" {
				want = nil
			}
			j := Judge{Batch: func(context.Context, any, map[string]JudgeImage, []JudgeQuestion) ([]byte, []RequestUsage, error) {
				return []byte(tc.data), append([]RequestUsage(nil), want...), tc.err
			}}
			a, u, err := j.Nouls(context.Background(), "state", []JudgeQuestion{{ID: "q"}})
			if (err == nil) != tc.valid || !reflect.DeepEqual(u, want) {
				t.Fatalf("answers=%v usage=%+v err=%v", a, u, err)
			}
			if tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("lost provider error: %v", err)
			}
			if tc.valid && a["q"] != .75 {
				t.Fatal(a)
			}
		})
	}
}

func checkJudgeNoulBatches(t *testing.T) {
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
	if err != nil || len(answers) != 95 || len(usage) != 3 || ReportedInput(usage) != 30 || !reflect.DeepEqual(sizes, []int{15, 40, 40}) {
		t.Fatalf("answers=%d usage=%+v sizes=%v err=%v", len(answers), usage, sizes, err)
	}
	for _, value := range answers {
		if value != .75 {
			t.Fatal(value)
		}
	}
	checkJudgeErrors(t, j, key, qs)
}

func checkJudgeImageRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("TypeSafe-Danger-Zone-Images"); got != "true" {
			t.Errorf("danger-zone header: %q", got)
		}
		var body struct {
			State     map[string]string                     `json:"state"`
			Assets    map[string]map[string]json.RawMessage `json:"assets"`
			Questions map[string]noulQuestion               `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		// Wire names are written out so a renamed production tag breaks this test instead of moving both sides (§12.9).
		want := map[string]map[string]string{
			"shot": {"type": "image", "format": "png", "data_base64": base64.StdEncoding.EncodeToString([]byte("png data"))},
			"logo": {"type": "image", "format": "jpeg", "data_base64": base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8})},
		}
		if len(body.Assets) != len(want) {
			t.Errorf("assets: %v", body.Assets)
		}
		for ref, fields := range want {
			got := body.Assets[ref]
			if len(got) != len(fields) {
				t.Errorf("%s asset fields: %v", ref, got)
			}
			for key, value := range fields {
				var decoded string
				if raw, ok := got[key]; !ok || json.Unmarshal(raw, &decoded) != nil || decoded != value {
					t.Errorf("%s asset %s: %s", ref, key, got[key])
				}
			}
		}
		if !reflect.DeepEqual(body.State, map[string]string{"screen": "shot"}) {
			t.Errorf("state: %+v", body.State)
		}
		if q, ok := body.Questions["clipped"]; !ok || len(body.Questions) != 1 || q.Type != "noul" || q.Criteria["true"] != "yes" {
			t.Errorf("questions: %+v", body.Questions)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{"clipped": map[string]float64{"noul": .25}}, "usage": map[string]int{"input_tokens": 5, "output_tokens": 7}})
	}))
	defer server.Close()
	images := map[string]JudgeImage{
		"shot": {Format: "png", Data: []byte("png data")},
		"logo": {Format: "jpeg", Data: []byte{0xff, 0xd8}},
	}
	qs := []JudgeQuestion{{"clipped", "is it clipped?", "yes", "no"}}
	answers, usage, err := (Judge{URL: server.URL, HTTP: server.Client()}).NoulsImages(context.Background(), map[string]string{"screen": "shot"}, images, qs)
	if err != nil || answers["clipped"] != .25 || !reflect.DeepEqual(usage, []RequestUsage{{Usage: Usage{Input: 5, Output: 7, Known: UsageKnown{Input: true, Output: true}}}}) {
		t.Fatalf("answers=%v usage=%+v err=%v", answers, usage, err)
	}
}

func checkJudgeWithoutImages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("TypeSafe-Danger-Zone-Images"); got != "" {
			t.Errorf("danger-zone header without images: %q", got)
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if _, ok := body["assets"]; ok {
			t.Errorf("assets key without images: %s", body["assets"])
		}
		if string(body["state"]) != `"task state"` {
			t.Errorf("state: %s", body["state"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{"q": map[string]float64{"noul": .5}}, "usage": map[string]int{"input_tokens": 3}})
	}))
	defer server.Close()
	answers, usage, err := (Judge{URL: server.URL, HTTP: server.Client()}).Nouls(context.Background(), "task state", []JudgeQuestion{{ID: "q"}})
	if err != nil || answers["q"] != .5 || len(usage) != 1 || usage[0].Usage != (Usage{Input: 3, Known: UsageKnown{Input: true}}) {
		t.Fatalf("answers=%v usage=%+v err=%v", answers, usage, err)
	}
}

func checkJudgeReportedUsage(t *testing.T) {
	for _, google := range []bool{false, true} {
		for _, reported := range []bool{false, true} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := map[string]any{"answers": map[string]any{"q": map[string]float64{"noul": .5}, "q0": map[string]float64{"noul": .5}}}
				if reported {
					body["usage"] = map[string]int{"input_tokens": 0, "output_tokens": 0, "total_input_tokens": 0}
				}
				_ = json.NewEncoder(w).Encode(body)
			}))
			_, usage, err := (Judge{Model: "fixture", Google: google, URL: server.URL}).Nouls(t.Context(), "state", []JudgeQuestion{{ID: "q"}})
			server.Close()
			want := RequestUsage{Model: "fixture", Usage: Usage{Known: UsageKnown{Input: reported, Output: reported && !google}}}
			if err != nil || !reflect.DeepEqual(usage, []RequestUsage{want}) {
				t.Fatalf("google=%v reported=%v usage=%+v err=%v", google, reported, usage, err)
			}
		}
	}
}

func checkJudgeImageValidation(t *testing.T) {
	sent := make(chan struct{}, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent <- struct{}{}
		w.WriteHeader(500)
	}))
	defer server.Close()
	j := Judge{URL: server.URL, HTTP: server.Client()}
	qs := []JudgeQuestion{{ID: "q"}}
	for _, c := range []struct {
		name  string
		image JudgeImage
	}{
		{"no_format", JudgeImage{Data: []byte("png")}},
		{"no_data", JudgeImage{Format: "png"}},
	} {
		_, usage, err := j.NoulsImages(context.Background(), "s", map[string]JudgeImage{"shot": c.image}, qs)
		if err == nil || !strings.Contains(err.Error(), `"shot"`) || len(usage) != 0 {
			t.Fatalf("%s: usage=%+v err=%v", c.name, usage, err)
		}
	}
	for _, tc := range []struct {
		state any
		qs    []JudgeQuestion
	}{
		{make(chan int), qs},
		{"s", []JudgeQuestion{{ID: "q"}, {ID: "q"}}},
	} {
		_, usage, err := j.NoulsImages(t.Context(), tc.state, nil, tc.qs)
		if err == nil || len(usage) != 0 {
			t.Fatalf("pre-send failure: usage=%+v err=%v", usage, err)
		}
	}
	if len(sent) != 0 {
		t.Fatalf("invalid images sent %d requests", len(sent))
	}
}

func checkNoulsConcurrentBatches(t *testing.T) {
	t.Parallel()
	t.Run("bounded_reverse", testNoulsBounded)
	t.Run("cancel_on_error", testNoulsCancel)
}

func testNoulsCancel(t *testing.T) {
	ctx, arrivals, canceled, done := startBatchJudge(t)
	first := make([]batchArrival, 4)
	for i := range first {
		first[i] = takeBatch(t, ctx, arrivals)
	}
	first[0].release <- 200
	fifth := takeBatch(t, ctx, arrivals) // Account the successful batch before the failure.
	first[1].release <- 422
	r := takeBatchResult(t, ctx, done)
	var status *JudgeStatusError
	if !errors.As(r.err, &status) || status.Status != 422 || r.answers != nil || len(r.usage) != 5 || ReportedInput(r.usage) != first[0].id+1 {
		t.Fatalf("partial failure: %+v", r)
	}
	successes := 0
	for _, request := range r.usage {
		want := RequestUsage{Failed: true}
		if request.Usage.Known.Input {
			successes++
			want = RequestUsage{Usage: Usage{Input: first[0].id + 1, Known: UsageKnown{Input: true}}}
		}
		if request != want {
			t.Fatalf("canceled batch outcome: %+v want %+v", request, want)
		}
	}
	if successes != 1 {
		t.Fatalf("successful requests=%d", successes)
	}
	want := map[int]bool{first[2].id: true, first[3].id: true, fifth.id: true}
	for range 3 {
		select {
		case id := <-canceled:
			if !want[id] {
				t.Fatalf("unexpected cancellation %d", id)
			}
			delete(want, id)
		case <-ctx.Done():
			t.Fatal("remaining batch was not canceled")
		}
	}
}

func takeBatchResult(t *testing.T, ctx context.Context, done <-chan batchResult) batchResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-ctx.Done():
		t.Fatal("Nouls did not join its requests")
		return batchResult{}
	}
}

type batchResult struct {
	answers map[string]float64
	usage   []RequestUsage
	err     error
}

func takeBatch(t *testing.T, ctx context.Context, arrivals <-chan batchArrival) batchArrival {
	t.Helper()
	select {
	case a := <-arrivals:
		return a
	case <-ctx.Done():
		t.Fatal("batch did not arrive")
		return batchArrival{}
	}
}

type batchArrival struct {
	id      int
	release chan int
	written chan struct{}
}

func startBatchJudge(t *testing.T) (context.Context, chan batchArrival, chan int, <-chan batchResult) {
	arrivals, canceled := make(chan batchArrival, 5), make(chan int, 5)
	ctx, cancel := authTestContext(t)
	active := make(chan struct{}, 4)
	t.Cleanup(cancel)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			t.Error("more than four concurrent requests")
		}
		var body struct {
			Questions map[string]noulQuestion `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		id := 5
		for key := range body.Questions {
			n, err := strconv.Atoi(key)
			if err != nil {
				t.Error(err)
				return
			}
			id = min(id, n/40)
		}
		release := make(chan int, 1)
		written := make(chan struct{})
		defer close(written)
		arrivals <- batchArrival{id, release, written}
		select {
		case status := <-release:
			if status != 200 {
				w.WriteHeader(status)
				return
			}
			answers := map[string]any{}
			for key := range body.Questions {
				n, _ := strconv.Atoi(key)
				answers[key] = map[string]float64{"noul": float64(n) / 200}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": id + 1}})
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
			canceled <- id
		case <-ctx.Done():
		}
	}))
	t.Cleanup(server.Close)
	// Cleanup cancellation must happen before Close waits for blocked handlers.
	t.Cleanup(cancel)
	qs := make([]JudgeQuestion, 200)
	for i := range qs {
		qs[i] = JudgeQuestion{ID: fmt.Sprint(i), Instructions: "read"}
	}
	done := make(chan batchResult, 1)
	go func() {
		a, u, err := (Judge{URL: server.URL, HTTP: server.Client()}).Nouls(ctx, "state", qs)
		done <- batchResult{a, u, err}
	}()
	return ctx, arrivals, canceled, done
}

func testNoulsBounded(t *testing.T) {
	ctx, arrivals, _, done := startBatchJudge(t)
	first := make([]batchArrival, 4)
	for i := range first {
		first[i] = takeBatch(t, ctx, arrivals)
	}
	writeBatch(t, ctx, first[3])
	fifth := takeBatch(t, ctx, arrivals)
	writeBatch(t, ctx, fifth)
	for i := 2; i >= 0; i-- {
		writeBatch(t, ctx, first[i])
	}
	r := takeBatchResult(t, ctx, done)
	if r.err != nil || len(r.usage) != 5 || ReportedInput(r.usage) != 15 || len(r.answers) != 200 {
		t.Fatalf("result: %+v answers=%d", r, len(r.answers))
	}
	for i := 0; i < 200; i++ {
		if r.answers[fmt.Sprint(i)] != float64(i)/200 {
			t.Fatalf("ID %d merged incorrectly", i)
		}
	}
}

func writeBatch(t *testing.T, ctx context.Context, batch batchArrival) {
	t.Helper()
	batch.release <- 200
	select {
	case <-batch.written:
	case <-ctx.Done():
		t.Fatal("released response was not written")
	}
}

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
