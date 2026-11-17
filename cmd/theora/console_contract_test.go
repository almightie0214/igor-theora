package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"

	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleLogSummaries(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 2)
	ctx := context.Background()
	cases := []struct {
		kind, payload, label, text string
		more                       bool
	}{
		{"model_request", `{"Items":[{},{}]}`, "모델", "대화 2개", true},
		{"model_request", `{"Keep":3,"Append":[{},{}]}`, "모델", "대화 5개", true},
		{"model_response", `{"Model":"m","Usage":{"Input":10,"CachedInput":6,"Output":3},"Items":[{"type":"message","content":[{"text":"hello"}]}]}`, "모델", "hello", true},
		{"tool_call", `{"name":"read_file","arguments":"{\"path\":\"a.go\"}"}`, "read_file", "a.go", true},
		{"tool_call", `{"name":"read_file","arguments":{"paths":["a.md","b.md","a.md"]}}`, "read_file", "a.md, b.md", true},
		{"tool_call", `{"name":"read_file","arguments":{"paths":["a.md"],"limit":50}}`, "read_file", "a.md:1-50", true},
		{"tool_call", `{"name":"read_output","arguments":{"call_id":"gate-7589-4"}}`, "read_output", "gate-7589-4", true},
		{"tool_call", `{"name":"read_output","arguments":{"call_id":"gate-7589-4","offset":1,"limit":200}}`, "read_output", "gate-7589-4:1-200", true},
		{"tool_call", `{"name":"read_output","arguments":{"call_id":"gate-7589-4","offset":5}}`, "read_output", "gate-7589-4:5-204", true},
		{"tool_call", `{"name":"read_output","arguments":{"call_id":"gate-7589-4","limit":10}}`, "read_output", "gate-7589-4:1-10", true},
		{"tool_call", `{"name":"diff","arguments":{}}`, "diff", "base..candidate", true},
		{"tool_call", `{"name":"diff","arguments":{"from":"a1","to":"b2","path":"x.go"}}`, "diff", "a1..b2 · x.go", true},
		{"tool_call", `{"name":"submit_review","arguments":{"verdict":"pass","summary":"ok\nmore"}}`, "submit_review", "통과 · ok", true},
		{"tool_call", `{"name":"submit_review","arguments":{"verdict":"changes_requested","findings":[{"severity":"blocking"},{"severity":"minor"},{"severity":"blocking"}],"summary":"bad"}}`, "submit_review", "변경 요청 · blocking 2 · bad", true},
		{"tool_call", `{"name":"submit_review","arguments":{"verdict":"pass","summary":"\nmore"}}`, "submit_review", "통과", true},
		{"tool_call", `{"name":"skill","arguments":{"name":"grill"}}`, "skill", "grill", true},
		{"tool_call", `{"name":"escalate","arguments":{"to":"human","reason":"1. a\n2. b"}}`, "escalate", "human · 1. a", true},
		{"tool_call", `{"name":"submit_review","arguments":{"verdict":"maybe","summary":"unsure"}}`, "submit_review", `{"verdict":"maybe","summary":"unsure"}`, true},
		{"tool_call", `{"name":"mystery","arguments":{"name":"raw"}}`, "mystery", `{"name":"raw"}`, true},
		{"tool_call", `{"name":"read_output","arguments":{"call_id":123}}`, "read_output", `{"call_id":123}`, true},
		{"tool_call", `{"name":"skill","arguments":"{"}`, "skill", "{", true},
		{"tool_result", `{"output":"line one\nline two"}`, "결과", "2줄 · 17자", true},
		// A short field list still opens the detail; a note recorded without previous values names the new values.
		{"note", `{"operator_action":{"action":"update_goal","by":"human","changed":{"goal":{"design":"new design"},"task":{"spec":"new spec"}},"before":{"goal":{"design":"old design"},"task":{"spec":"old spec"}}}}`, "Goal 갱신", "human: Goal design · Task spec", true},
		{"note", `{"operator_action":{"action":"update_goal","by":"designer","changed":{"goal":{"title":"t","spec":"s"},"task":{"spec":"x","deps":["g/p"]}}}}`, "Goal 갱신", "설계자: Goal title · Goal spec · Task spec · 선행 +g/p", true},
	}
	checkSummaries(t, s, ctx, id, cases)
	var rows []struct {
		Run    int64 `json:"run"`
		Open   bool  `json:"open"`
		Header string
		Events []struct {
			Seq         int64
			Label, Text string
		}
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].Open || len(rows[0].Events) != len(cases) || !strings.Contains(rows[0].Header, "implement-r2") {
		t.Fatal(rows)
	}
	after := rows[0].Events[2].Seq
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, fmt.Sprintf("/api/log/g/t?after=%d&run=%d&attempt=1", after, id))), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].Open || len(rows[0].Events) != len(cases)-3 || rows[0].Events[0].Seq <= after {
		t.Fatal(rows)
	}
	checkConsoleStreamNotes(t, s, dir, id)
	t.Run("cache rates", checkEventSummaryUsage)
}

func caseConsoleServedSummary(t *testing.T) {
	for _, tc := range []struct{ payload, want string }{
		{`{"Model":"A","Served":["B"],"ModelHeaders":{"oPeNaI-mOdEl":["A"]}}`, "B"},
		{`{"Model":"A","Served":["A"],"ModelHeaders":{"openai-model":["B"]}}`, "B"},
		{`{"Model":"A","Served":["A","B","B","C",""],"ModelHeaders":{"OPENAI-MODEL":["C","D","B",""],"X-Codex-Safety-Buffering-Faster-Model":["X"]}}`, "B,C,D"},
		{`{"Model":"A","Served":["A"],"ModelHeaders":{"OpenAI-Model":["A"]}}`, ""},
		{`{"Model":"A","ModelHeaders":{"X-Codex-Safety-Buffering-Faster-Model":["B"],"X-Models-Etag":["C"]}}`, ""},
		{`{"Model":"A"}`, ""},
		{`{"Served":["B"],"ModelHeaders":{"OpenAI-Model":["C"]}}`, ""},
	} {
		row := consoleLogEvent(store.Event{Kind: "model_response", Payload: tc.payload})
		served, present := row["served"].([]string)
		if strings.Join(served, ",") != tc.want || present != (tc.want != "") {
			t.Fatalf("%s: served=%v", tc.payload, row["served"])
		}
		if present && row["requested_model"] != "A" {
			t.Fatalf("%s: requested_model=%v", tc.payload, row["requested_model"])
		}
	}
}

func caseConsoleServedProjection(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := contractContext(t)
	payload := `{"Provider":"codex","Model":"A","Account":"account","Served":["A","B"],"ModelHeaders":{"OpenAI-Model":["C"]},"Usage":{"Input":100,"CachedInput":25,"Output":7,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":50,"PrevInputKnown":true},"Items":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]}]}`
	designOK(t, s.AppendEvent(ctx, id, "model_response", payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	events, err := s.ScreenEvents(ctx, 0)
	designOK(t, err)
	runs, err := s.ScreenRuns(ctx, []int64{id}, 1<<63-1)
	designOK(t, err)
	messages := screenLogs("p", screenView{}, screenView{runs: runs, events: events})
	if len(messages) != 1 {
		t.Fatal(messages)
	}
	push := messages[0].data.(consoleRow)["runs"].([]consoleRow)[0]["events"].([]consoleRow)[0]
	raw, err := json.Marshal(push)
	designOK(t, err)
	var actual consoleRow
	designOK(t, json.Unmarshal(raw, &actual))
	var logs []struct{ Events []consoleRow }
	designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &logs))
	if len(logs) != 1 || len(logs[0].Events) != 1 || !reflect.DeepEqual(actual, logs[0].Events[0]) {
		t.Fatalf("push=%v api=%v", actual, logs)
	}
	if !reflect.DeepEqual(actual["served"], []any{"B", "C"}) || actual["requested_model"] != "A" || actual["usage"] != "입력 100 · 히트 25.0% · 재사용 50% · 출력 7" || actual["text"] != "answer" {
		t.Fatal(actual)
	}
}

func checkSummaries(t *testing.T, s *store.Store, ctx context.Context, id int64, cases []struct {
	kind, payload, label, text string
	more                       bool
}) {
	for _, tc := range cases {
		if err := s.AppendEvent(ctx, id, tc.kind, tc.payload, time.Now()); err != nil {
			t.Fatal(err)
		}
		row := consoleEvent(store.Event{Kind: tc.kind, Payload: tc.payload})
		if row["label"] != tc.label || row["text"] != tc.text || row["more"] != tc.more {
			t.Fatalf("%s: %+v", tc.kind, row)
		}
	}
}

func checkConsoleStreamNotes(t *testing.T, s *store.Store, dir string, id int64) {
	for _, kind := range []string{"commentary", "reply", "other"} {
		text := strings.Repeat("진행 <b>text</b> \n", 200)
		payload, err := json.Marshal(map[string]any{"design_stream": store.DesignStreamEvent{Request: 2, Attempt: 3, Item: 4, Kind: kind, Op: "append", Text: text, Provider: "codex", Model: "private"}})
		designOK(t, err)
		designOK(t, s.AppendEvent(context.Background(), id, "note", string(payload), time.Now()))
		var runs []struct{ Events []consoleRow }
		designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &runs))
		row := runs[0].Events[len(runs[0].Events)-1]
		want := consoleRow{"seq": row["seq"], "at": row["at"], "kind": "note", "design_stream": true}
		if kind == "commentary" {
			want["design_stream"] = "commentary"
			want["request"], want["attempt"], want["item"] = float64(2), float64(3), float64(4)
			want["op"], want["text"] = "append", text
		}
		if len(row) != len(want) || row["seq"] == nil || row["at"] == nil {
			t.Fatal(row)
		}
		for field, value := range want {
			if row[field] != value {
				t.Fatalf("%s %s: got %v, want %v", kind, field, row[field], value)
			}
		}
	}
}

func caseConsoleQuotasReadStoreOnly(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)

	path := secretsFileIn("codex-auth.json")
	raw := `{"account_id":"test-account","access_token":"secret-access","refresh_token":"secret-refresh","expires_at":"2020-01-01T00:00:00Z"}`
	writeTestFile(t, path, raw)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := homeQuotaStore(t).SaveQuota(context.Background(), "codex", store.Quota{Plan: "pro", Credits: "12", CreditState: "usable", Windows: []store.QuotaWindow{{Label: "1주", UsedPercent: 88}}}, at); err != nil {
		t.Fatal(err)
	}
	text := consoleGet(t, s, dir, "/api/quotas")
	for _, part := range []string{`"connected":true`, `"account":"test-account"`, `"used_percent":88`, `"plan":"pro"`, `"credit_state":"usable"`, `"provider":"claude"`, `"provider":"xai"`} {
		if !strings.Contains(text, part) {
			t.Fatal(text)
		}
	}
	if strings.Contains(text, "secret-") {
		t.Fatal("credential leak", text)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != raw {
		t.Fatalf("auth changed: %s %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	text = consoleGet(t, s, dir, "/api/quotas")
	if strings.Contains(text, `"connected":true`) || !strings.Contains(text, `"used_percent":88`) {
		t.Fatal(text)
	}
}

func caseConsoleRoutesAndHeaders(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/", "/tasks", "/done", "/projects", "/usage-view", "/settings", "/settings/accounts", "/settings/roles", "/settings/notify", "/settings/theme", "/static/theme.js", "/static/wa.js", "/static/webawesome/3.14.0/components/button/button.js", "/static/webawesome/3.14.0/styles/themes/default.css", "/static/lang.js", "/static/pipette.svg", "/static/console.css", "/static/console.js", "/static/views.js", "/api/snapshot", "/api/done", "/api/task/g/t", "/api/goal-tasks/g", "/api/log/g/t", "/api/usage?mode=analysis", "/api/quotas", "/api/settings"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			checkConsoleReadHeaders(t, path, out)
			if path == "/static/pipette.svg" {
				want, err := console.Files.ReadFile("pipette.svg")
				if err != nil {
					t.Fatal(err)
				}
				if out.Header().Get("Content-Type") != "image/svg+xml" || out.Body.String() != string(want) {
					t.Fatalf("%q body %q want %q", out.Header().Get("Content-Type"), out.Body.String(), want)
				}
			}
			req.Method = "POST"
			allow := "GET"
			if path == "/settings/roles" {
				req.Method = "PUT"
				allow = "GET, POST"
			}
			out = httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if out.Code != 405 || out.Header().Get("Allow") != allow {
				t.Fatal(out)
			}
			req.Method = "GET"
			req.Host = "foreign.test:1234"
			out = httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if out.Code != 403 {
				t.Fatal(out)
			}
		})
	}
	for _, path := range []string{"/settings/nope", "/static/nope.svg", "/static/index.html", "/static/../ui.go", "/static/webawesome/3.14.0/../console.js", "/static/webawesome/3.14.0/%2e%2e/console.js", "/static/webawesome/3.14.0/%5cconsole.js", "/static/webawesome/3.14.0//components/button/button.js", "/static/webawesome/3.14.0/LICENSE.md", "/static/webawesome/other/components/button/button.js", "/static/webawesome/3.14.0/nope.js", "/api/nope", "/api/task/g/t/extra", "/tasks/extra"} {
		req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 404 {
			t.Fatalf("%s: %d", path, out.Code)
		}
	}
	for _, site := range []string{"cross-site", "same-site"} {
		req := httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil)
		req.Header.Set("Sec-Fetch-Site", site)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != http.StatusForbidden {
			t.Fatal(out)
		}
	}
	caseConsoleBundleRoutes(t, handler)
}

func checkConsoleReadHeaders(t *testing.T, path string, out *httptest.ResponseRecorder) {
	t.Helper()
	cache := "no-store"
	if strings.HasPrefix(path, "/static/") && path != "/static/lang.js" {
		cache = "no-cache"
		if strings.HasPrefix(path, "/static/webawesome/3.14.0/") {
			cache = "public, max-age=31536000, immutable"
		}
		if out.Header().Get("ETag") == "" {
			t.Fatal("missing static ETag", path)
		}
	} else if out.Header().Get("ETag") != "" {
		t.Fatal("unexpected dynamic ETag", path)
	}
	csp := "default-src 'self'"
	if strings.HasPrefix(out.Header().Get("Content-Type"), "text/html") {
		csp = console.IndexCSP()
	}
	if out.Code != 200 || out.Header().Get("Content-Security-Policy") != csp || out.Header().Get("Cache-Control") != cache {
		t.Fatalf("%d %s %v", out.Code, out.Body, out.Header())
	}
}

func caseConsoleCompression(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/api/snapshot", "/static/console.js", "/static/webawesome/3.14.0/components/button/button.js", "/static/webawesome/3.14.0/styles/themes/default.css", "/", "/static/lang.js", "/icon-32.png", "/static/pipette.svg"} {
		plain := consoleGetRequest(handler, path)
		if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || !strings.Contains(plain.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatal(path, plain.Code, plain.Header())
		}
		for _, encoding := range []string{"gzip", "br, gzip;q=0.5", "gzip;q=0", "br", "notgzip"} {
			req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
			req.Header.Set("Accept-Encoding", encoding)
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			compressed := (encoding == "gzip" || encoding == "br, gzip;q=0.5") && !strings.HasPrefix(plain.Header().Get("Content-Type"), "image/")
			body := out.Body.Bytes()
			if compressed {
				if out.Header().Get("Content-Encoding") != "gzip" || out.Header().Get("Content-Length") != "" || !strings.Contains(out.Header().Get("Vary"), "Accept-Encoding") {
					t.Fatal(path, encoding, out.Header())
				}
				reader, err := gzip.NewReader(bytes.NewReader(body))
				designOK(t, err)
				body, err = io.ReadAll(reader)
				designOK(t, err)
				designOK(t, reader.Close())
			} else if out.Header().Get("Content-Encoding") != "" {
				t.Fatal(path, encoding, out.Header())
			}
			if out.Code != 200 || !bytes.Equal(body, plain.Body.Bytes()) {
				t.Fatalf("%s %s: status=%d body differs", path, encoding, out.Code)
			}
		}
	}
}

func caseConsoleStaticRevalidation(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	js := consoleGetRequest(handler, "/static/console.js")
	css := consoleGetRequest(handler, "/static/console.css")
	etag := js.Header().Get("ETag")
	if etag == "" || etag == css.Header().Get("ETag") {
		t.Fatal("content ETags", js.Header(), css.Header())
	}
	for _, path := range []string{"/static/console.js", "/static/console.js?v=other", "/static/webawesome/3.14.0/components/button/button.js"} {
		asset := consoleGetRequest(handler, path)
		checkConsoleRevalidation(t, handler, path, asset.Header().Get("ETag"))
	}
}

func checkConsoleRevalidation(t *testing.T, handler http.Handler, path, etag string) {
	t.Helper()
	cache := "no-cache"
	if strings.HasPrefix(path, "/static/webawesome/3.14.0/") {
		cache = "public, max-age=31536000, immutable"
	}
	for _, encoding := range []string{"", "gzip"} {
		for _, tag := range []string{etag, "W/" + etag, `"other", ` + etag, "*", `"different"`} {
			req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
			req.Header.Set("If-None-Match", tag)
			req.Header.Set("Accept-Encoding", encoding)
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if tag == `"different"` {
				compareEqual(t, out.Code, http.StatusOK)
				continue
			}
			if out.Code != http.StatusNotModified || out.Body.Len() != 0 || out.Header().Get("Content-Encoding") != "" || out.Header().Get("ETag") != etag || out.Header().Get("Cache-Control") != cache {
				t.Fatalf("%s %s: %d %v body=%d", encoding, tag, out.Code, out.Header(), out.Body.Len())
			}
		}
	}
}

func caseConsoleVersionedAssets(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	page := consoleGetRequest(handler, "/")
	compareEqual(t, page.Code, http.StatusOK)
	maps := regexp.MustCompile(`<script\b[^>]*\btype="importmap"[^>]*>([\s\S]*?)</script>`).FindAllStringSubmatch(page.Body.String(), -1)
	if len(maps) != 1 {
		t.Fatalf("expected one import map, got %d", len(maps))
	}
	var importMap struct{ Imports map[string]string }
	designOK(t, json.Unmarshal([]byte(maps[0][1]), &importMap))
	digest := sha256.Sum256([]byte(maps[0][1]))
	wantCSP := "default-src 'self'; script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'"
	compareEqual(t, page.Header().Get("Content-Security-Policy"), wantCSP)
	base, err := url.Parse("http://localhost:1234/")
	designOK(t, err)
	imports := map[string]string{}
	for key, value := range importMap.Imports {
		imports[consoleResolvedURL(t, base, key).String()] = consoleResolvedURL(t, base, value).String()
	}
	roots := regexp.MustCompile(`<(?:script|link)\b[^>]*\b(?:src|href)="([^"]+)"`).FindAllStringSubmatch(page.Body.String(), -1)
	queue := []*url.URL{}
	for _, root := range roots {
		asset := consoleResolvedURL(t, base, root[1])
		if strings.HasPrefix(asset.Path, "/static/") {
			queue = append(queue, asset)
		}
	}
	seen := checkConsoleModuleTree(t, handler, queue, imports)
	for _, path := range []string{"/static/console.js", "/static/console.css", "/static/graph.js", "/static/lang.js", "/static/wa.js", "/static/webawesome/3.14.0/components/button/button.js", "/static/webawesome/3.14.0/styles/themes/default.css"} {
		if !seen[path] {
			t.Fatalf("asset traversal did not reach %s", path)
		}
	}
	for _, tc := range []struct{ path, cache string }{
		{"/static/console.js?v=other", "no-cache"},
		{"/static/console.css?v=" + consolePageHash, "no-cache"},
		{"/static/lang.js?v=" + consolePageHash, "no-store"},
		{"/static/webawesome/3.14.0/components/button/button.js?v=other", "public, max-age=31536000, immutable"},
	} {
		out := consoleGetRequest(handler, tc.path)
		compareEqual(t, out.Code, http.StatusOK)
		compareEqual(t, out.Header().Get("Cache-Control"), tc.cache)
		compareEqual(t, out.Header().Get("Content-Security-Policy"), "default-src 'self'")
	}
}

func consoleResolvedURL(t *testing.T, base *url.URL, reference string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(reference)
	designOK(t, err)
	return base.ResolveReference(parsed)
}

func checkConsoleModuleTree(t *testing.T, handler http.Handler, queue []*url.URL, imports map[string]string) map[string]bool {
	t.Helper()
	seen, paths := map[string]bool{}, map[string]bool{}
	pattern := regexp.MustCompile(`(?m)^\s*(?:(?:import|export)\s+(?:[^;]*?\s+from\s+)?|(?:const\b[^\n;]*?=\s*)?await\s+import\(\s*|@import\s+url\(\s*)['"]([^'"]+)['"]`)
	for len(queue) > 0 {
		asset := queue[0]
		queue = queue[1:]
		if seen[asset.String()] {
			continue
		}
		seen[asset.String()], paths[asset.Path] = true, true
		if asset.Host != "localhost:1234" || !strings.HasPrefix(asset.Path, "/static/") || asset.Path == "/static/elk.bundled.js" {
			t.Fatalf("unexpected first-page asset %s", asset)
		}
		out := consoleGetRequest(handler, asset.RequestURI())
		compareEqual(t, out.Code, http.StatusOK)
		compareEqual(t, out.Header().Get("Content-Security-Policy"), "default-src 'self'")
		if asset.Path == "/static/lang.js" {
			compareEqual(t, asset.RawQuery, "")
			compareEqual(t, out.Header().Get("Cache-Control"), "no-store")
			continue
		}
		version := consolePageHash
		if asset.Path == "/static/console.css" {
			version = consoleStyleHash
		}
		if (!strings.HasPrefix(asset.Path, "/static/webawesome/3.14.0/") && asset.Query().Get("v") != version) || out.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("unversioned first-page asset %s: %v", asset, out.Header())
		}
		for _, match := range pattern.FindAllStringSubmatch(out.Body.String(), -1) {
			next := consoleResolvedURL(t, asset, match[1])
			if mapped, ok := imports[next.String()]; ok {
				next = consoleResolvedURL(t, asset, mapped)
			}
			queue = append(queue, next)
		}
	}
	return paths
}

func caseConsoleCompressionBodyRules(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	for _, status := range []int{http.StatusOK, http.StatusNoContent} {
		routes := []consoleRoute{{path: "/body", method: "GET", serve: func(w http.ResponseWriter, r *http.Request, _ consoleTarget, _ *consoleControl) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Vary", "Accept, aCcEpT")
			w.Header().Add("Vary", "Accept-Encoding, accept-encoding")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(status)
			if status == http.StatusOK {
				_, _ = io.WriteString(w, "body")
			}
		}}}
		h := uiHandlerRoutes(s, dir, "127.0.0.1:1234", "", nil, nil, routes)
		req := httptest.NewRequest("GET", "http://localhost:1234/body", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Header().Get("Vary") != "Accept, Accept-Encoding" {
			t.Fatal("compression lost route negotiation", out.Header())
		}
		if status == http.StatusNoContent {
			if out.Code != status || out.Body.Len() != 0 || out.Header().Get("Content-Encoding") != "" {
				t.Fatal(out.Code, out.Header(), out.Body)
			}
		} else if out.Header().Get("Content-Length") != "" || out.Header().Get("Content-Encoding") != "gzip" {
			t.Fatal(out.Header())
		}
	}
}

func caseConsoleBundleRoutes(t *testing.T, handler http.Handler) {
	for _, name := range []string{"console.js", "console.css"} {
		req := httptest.NewRequest("GET", "http://localhost:1234/static/"+name, nil)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		want := joinedBundle(t, console.Files, name+".d")
		if out.Code != 200 || out.Header().Get("Content-Type") != console.AssetType(name) || out.Body.String() != string(want) {
			t.Fatalf("%s: %d %q body %d want %d", name, out.Code, out.Header().Get("Content-Type"), out.Body.Len(), len(want))
		}
	}
	for _, path := range []string{"/static/nope.js", "/static/console.js.d/00-console.js", "/static/x.exe"} {
		req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 404 {
			t.Fatalf("%s: %d", path, out.Code)
		}
	}
	caseConsoleBundleFragment(t)
}

func caseConsoleBundleFragment(t *testing.T) {
	const added = "ADDED"
	fake := fstest.MapFS{
		"console.js.d/00-early.js": {Data: []byte("EARLY")},
		"console.js.d/20-late.js":  {Data: []byte("LATE")},
		"console.js.d/10-added.js": {Data: []byte(added)},
	}
	req := httptest.NewRequest("GET", "http://localhost:1234/static/console.js", nil)
	out := httptest.NewRecorder()
	http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !console.StaticKnown(fake, r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		console.ServeStatic(w, r, fake)
	}).ServeHTTP(out, req)
	if out.Code != 200 || out.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || out.Body.String() != "EARLY"+added+"LATE" {
		t.Fatalf("%d %q %s", out.Code, out.Body.String(), out.Header().Get("Content-Type"))
	}
	previous := out.Header().Get("ETag")
	fake["console.js.d/10-added.js"].Data = []byte("CHANGED")
	req.Header.Set("If-None-Match", previous)
	out = httptest.NewRecorder()
	console.ServeStatic(out, req, fake)
	if out.Code != 200 || out.Body.String() != "EARLYCHANGEDLATE" || out.Header().Get("ETag") == previous {
		t.Fatal("changed bundle was not revalidated by content", out.Code, out.Header(), out.Body)
	}
	req.Header.Set("If-None-Match", out.Header().Get("ETag"))
	out = httptest.NewRecorder()
	console.ServeStatic(out, req, fake)
	if out.Code != http.StatusNotModified || out.Body.Len() != 0 {
		t.Fatal("unchanged bundle was not revalidated", out.Code, out.Body)
	}
}

func TestConsoleWebAwesomeStaticPaths(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
	}{
		{"webawesome/3.14.0/components/button/button.js", true},
		{"webawesome/3.14.0/styles/themes/default.css", true},
		{"webawesome/other/chunk.js", false},
		{"other/chunk.js", false},
		{"webawesome/3.14.0/metadata.json", false},
		{"webawesome/3.14.0/LICENSE.txt", false},
		{"webawesome/3.14.0/../console.js", false},
		{"webawesome/3.14.0//chunk.js", false},
		{"webawesome/3.14.0/./chunk.js", false},
		{"/webawesome/3.14.0/chunk.js", false},
		{`webawesome/3.14.0/dir\chunk.js`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := fstest.MapFS{tc.name: {Data: []byte("asset")}}
			data, err := console.AssetBytes(fake, tc.name)
			if (err == nil) != tc.allow || (tc.allow && string(data) != "asset") {
				t.Fatalf("read %q: %q %v", tc.name, data, err)
			}
			compareEqual(t, console.AssetType(tc.name) != "", tc.allow)
			compareEqual(t, console.StaticKnown(fake, "/static/"+tc.name), tc.allow)
			req := httptest.NewRequest("GET", "http://localhost:1234/static/asset", nil)
			req.URL.Path = "/static/" + tc.name
			out := httptest.NewRecorder()
			compareEqual(t, console.ServeStatic(out, req, fake), true)
			if tc.allow {
				compareEqual(t, out.Code, http.StatusOK)
				compareEqual(t, out.Body.String(), "asset")
				compareEqual(t, out.Header().Get("Cache-Control"), "public, max-age=31536000, immutable")
			} else {
				compareEqual(t, out.Code, http.StatusNotFound)
			}
		})
	}
}

func joinedBundle(t *testing.T, fsys fs.FS, dir string) []byte {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	var buf []byte
	for _, name := range names {
		data, err := fs.ReadFile(fsys, dir+"/"+name)
		if err != nil {
			t.Fatal(err)
		}
		buf = append(buf, data...)
	}
	return buf
}

func caseConsoleSnapshotHidesClosedAndDone(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	seedStatusFixGoal(t, s, "done")
	if _, err := s.CloseGoal(context.Background(), "g", "retired", "human"); err != nil {
		t.Fatal(err)
	}
	var d consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Tasks) != 0 || len(d.Inbox) != 0 || d.Counts["done"] != 1 {
		t.Fatalf("snapshot: %+v", d)
	}
	if text := consoleGet(t, s, dir, "/api/done"); !strings.Contains(text, "fix-7-1") {
		t.Fatal(text)
	}
}

func caseConsoleReadSources(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	for _, s := range []*store.Store{sa, sb} {
		ref := seedTask(t, s)
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		if s == sa {
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
		}
	}
	h := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	sources := consoleProjectSources(a).Sources
	if len(sources) != 2 {
		t.Fatal("expected two readable sources", sources)
	}
	for i, source := range sources {
		for _, path := range []string{"/api/goal/g", "/api/goal-tasks/g", "/api/task/g/t"} {
			out := consoleGetRequest(h, path+"?project="+source.ID)
			var row map[string]any
			compareEqual(t, out.Code, 200)
			compareEqual(t, json.Unmarshal(out.Body.Bytes(), &row), nil)
			compareEqual(t, row["project"], source.ID)
			status := []string{"done", "running"}[i]
			if path == "/api/goal/g" || path == "/api/goal-tasks/g" {
				if row["status"] != []string{"done", "open"}[i] {
					t.Fatal("Goal status", row)
				}
				tasks := row["tasks"].([]any)
				if len(tasks) != 1 {
					t.Fatal("source Task rows", tasks)
				}
				row = tasks[0].(map[string]any)
			}
			compareEqual(t, []any{row["id"], row["status"], row["project"]}, []any{"t", status, source.ID})
		}
	}
	for _, path := range []string{
		"/api/task/g/t?project=unknown",
		"/api/task/g/t?project=" + sources[1].ID + "&project=" + sources[1].ID,
		"/api/goal/g?project=" + sources[1].ID + "&q=extra", "/api/task/g/t?project=%ZZ",
		"/api/goal-tasks/g?project=" + sources[1].ID + "&q=extra",
		"/api/goal-tasks/g?project=unknown", "/api/goal-tasks/g?project=%ZZ",
		"/api/done?page=0", "/api/usage?by=invalid", "/api/usage?by=%ZZ",
	} {
		if out := consoleGetRequest(h, path); out.Code != 400 {
			t.Fatal(path, out.Code, out.Body)
		}
	}
}

func consoleGet(t *testing.T, s *store.Store, dir, path string) string {
	req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
	out := httptest.NewRecorder()
	uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatalf("%s: %d %s", path, out.Code, out.Body)
	}
	return out.Body.String()
}

func consoleIndex(t *testing.T, project string) string {
	data, err := console.Files.ReadFile("index.html")
	if err == nil {
		data, err = console.LanguagePage(data, "ko")
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func seedStatusFixGoal(t *testing.T, s *store.Store, status string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"fix-7-1","title":"fix","spec":"fix","tasks":[{"id":"fix","title":"fix","spec":"fix","touches":["fix.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "fix-7-1", ID: "fix"}
	switch status {
	case "closed":
		transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "operator"})
	case "blocked":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed})
	case "done":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "fixed"})
	}
}
