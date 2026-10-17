package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

type goalAPIValue struct {
	ID, Title, Summary, Spec, Design, Status string
	Issue, Seq                               int
	Tasks                                    []goalAPITask
}

type goalAPITask struct {
	ID, Title, Status string
	Seq               int
}

func TestConsoleGoalAPI(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	goal := graph.Goal{ID: "g", Title: "Goal title", Summary: "Goal summary", Spec: "# Spec\n\n<raw>", Design: "# Design\n\n**canonical**"}
	// Registration order differs from the issue card's id order.
	tasks := []graph.Task{
		{GoalID: "g", ID: "z", Title: "Last", Spec: "z", Status: graph.Pending, Touches: []string{"core/"}},
		{GoalID: "g", ID: "a", Title: "First", Spec: "a", Status: graph.ReadyStatus, Touches: []string{"cmd/"}},
	}
	if err := s.AddGoal(ctx, goal, tasks, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGoalIssue(ctx, "g", 104); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Goal(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	var got goalAPIValue
	want := goalAPIValue{ID: goal.ID, Title: goal.Title, Summary: goal.Summary, Spec: goal.Spec, Design: goal.Design, Status: "open", Issue: 104, Seq: stored.Seq}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &got); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "goal-review", "z"} {
		storedTask, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		want.Tasks = append(want.Tasks, goalAPITask{ID: id, Title: storedTask.Title, Status: string(storedTask.Status), Seq: storedTask.Seq})
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("goal = %+v; want %+v", got, want)
	}
	if _, err := s.CloseGoal(ctx, "g", "closed for test", "human"); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "closed" || got.Tasks[0].Status != "blocked" || got.Tasks[1].Status != "blocked" {
		t.Fatalf("closed goal = %+v", got)
	}
}

func TestConsoleGoalAPIUnknown(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/api/goal/missing", "/api/goal/", "/api/goal/g/extra"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
		if out.Code != http.StatusNotFound {
			t.Fatalf("%s = %d %s", path, out.Code, out.Body)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err, code := consoleAPI(httptest.NewRequest("GET", "/api/goal/g", nil).WithContext(ctx), s, dir)
	if err == nil || code != http.StatusInternalServerError {
		t.Fatalf("failed store read = %d, %v", code, err)
	}
}

func TestConsoleDetailTabs(t *testing.T) {
	t.Parallel()
	html := mustConsoleAsset(t, "index.html")
	requireConsoleText(t, html, `data-detail-tab="log" class="active" aria-selected="true">로그`, `data-detail-tab="task" aria-selected="false" tabindex="-1">개요`, `data-detail-tab="goal" aria-selected="false" tabindex="-1">Goal`, `id="raw" class="icon-btn" type="button" aria-pressed="false" aria-label="원본 보기"`, `id="log-copy"`, `id="detail-goal" hidden`)
	js := mustConsoleAsset(t, "console.js")
	requireConsoleText(t, js, "localStorage.getItem('detailTab')", "remember('detailTab',button.dataset.detailTab)", "$('raw').hidden=state.detailTab!=='log'", "if(state.detailTab==='goal')loadGoal()", "get(sourcePath('/api/goal/'+encodeURIComponent(goal),state.source))", "if(!state.task || state.goalRequest)return", "if(state.goal && !force){paintGoal();return;}", "if(serial!==state.detailSerial)return", "state.goal=null;state.goalRequest=null")
	views := mustConsoleAsset(t, "views.js")
	goal := consoleTextSection(t, views, "export function goalOverview", "export function taskOverview")
	requireConsoleText(t, goal, "goalLabel(g,true)", "md(g.summary)", "g.tasks.filter(t=>t.status==='done')", "${progress(g.tasks.length,done)}", "'[x]':'[ ]'", "<li data-task=", "<button data-user data-task=", "badge(t.status)", "selected===taskKey({...t,goal:g.id,project:g.project})", "md(g.design || g.spec)", `href="${esc(issueURL)}"`)
	task := consoleTextSection(t, views, "export function taskOverviewData", "export function roleEntryBadge")
	labels := []string{"['왜'", "['무엇을'", "['어떻게'", "['누가'", "['언제'", "['어디서'"}
	positions := []int{}
	for _, label := range labels {
		at := strings.Index(task, label)
		if at < 0 {
			t.Fatal("missing six-question row", label)
		}
		positions = append(positions, at)
	}
	for i := 1; i < len(positions); i++ {
		if positions[i] <= positions[i-1] {
			t.Fatalf("question order = %v", positions)
		}
	}
	requireConsoleText(t, task, "goal.summary || goal.title || t.goal_title", "what:t.title", "how:'spec 원문 참고'", "mdInline(esc(brief.why))", "mdInline(esc(brief.what))", "mdInline(esc(brief.how))", "t.runs.at(-1)", "run.stage", "run.round", "run.status", "badge(task.status)", "links(t.before)", "links(t.after)", "theora/${esc(t.goal+'/'+t.id)}/a${esc(t.attempt)}", "goal/${esc(t.goal)}", "t.touches", "<details><summary>완료 조건 · 변경 허용 경로 · spec 원문", "${md(t.spec)}", "t.runs.map")
	if strings.Contains(task, "goal-close") {
		t.Fatal("Goal close must not be in Task tab")
	}
	requireConsoleText(t, js, `$('detail-goal').innerHTML='<div id="goal-data"></div><div class="goal-close">`)
	css := mustConsoleAsset(t, "console.css")
	for _, selector := range []string{"#detail-goal{", "#detail-overview{"} {
		requireConsoleText(t, consoleTextSection(t, css, selector, "}"), "flex:1", "min-height:0", "overflow:auto")
	}
}

func TestConsoleMarkdownEscapes(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	md := consoleTextSection(t, views, "export function md(text)", "function mdInline")
	escaped := strings.Index(md, "const escaped = esc(text)")
	converted := strings.Index(md, "return mdBlocks(escaped.replace(")
	if escaped < 0 || converted <= escaped {
		t.Fatal("Markdown must pass the escaped input, not raw input, to block conversion")
	}
	inline := consoleTextSection(t, views, "function mdInline", "const mdItem")
	requireConsoleText(t, inline, "text.replace(", "<code>${code}</code>", "<strong>${mdInline(bold)}</strong>", "^https?:", "[a-z][a-z\\d+.-]*:", "safe && !/[\\x00-\\x1f\\x7f\\s\\\\]/.test(url)", ":mdInline(label)")
	blocks := consoleTextSection(t, views, "const mdItem", "const icon")
	requireConsoleText(t, blocks, "disabled", " checked", "'ul':'ol'", "depth===0", "<pre><code>${code.join('\\n')}</code></pre>", "#{1,4}", "<blockquote>", "&gt;", "<thead><tr>", "<p>${mdInline(paragraph.join('\\n'))}</p>")
}

func TestConsoleMarkdownRejectsControls(t *testing.T) {
	t.Parallel()
	inline := consoleTextSection(t, mustConsoleAsset(t, "views.js"), "function mdInline", "const mdItem")
	// Read the guard actually used by the link/text ternary, not a copy of it.
	match := regexp.MustCompile(`return safe && !/([^/]+)/\.test\(url\)\?`).FindStringSubmatch(inline)
	if len(match) != 2 {
		t.Fatal("missing URL rejection guard on link generation")
	}
	reject, err := regexp.Compile(match[1])
	if err != nil {
		t.Fatal(err)
	}
	requireConsoleText(t, inline, `?`+"`"+`<a href="${url}" rel="noopener noreferrer">${mdInline(label)}</a>`+"`"+`:mdInline(label);`)
	for _, url := range []string{`\u0001mailto:test@example.com`, `\u0001javascript:alert(1)`} {
		data := []byte(`{"id":"g","title":"G","spec":"goal","design":"[열기](` + url + `)","tasks":[{"id":"t","title":"T","spec":"task","touches":["cmd/"]}]}`)
		goal, _, _, err := graph.ParseGoalSpec(data)
		if err != nil {
			t.Fatal(err)
		}
		decoded := strings.TrimSuffix(strings.TrimPrefix(goal.Design, "[열기]("), ")")
		if !strings.HasPrefix(decoded, "\u0001") || !reject.MatchString(decoded) {
			t.Fatalf("JSON-decoded URL would reach the link branch: %q", decoded)
		}
	}
	controls := []rune{0x7f}
	for c := rune(0); c <= 0x1f; c++ {
		controls = append(controls, c)
	}
	for _, c := range controls {
		for _, url := range []string{"mailto:test@example.com", "javascript:alert(1)", "data:text/html,test"} {
			if !reject.MatchString(string(c) + url) {
				t.Fatalf("control U+%04X would reach the link branch: %q", c, url)
			}
		}
	}
	for _, url := range []string{"http://example.test/doc", "https://example.test/doc", "/doc", "./doc", "../doc", "doc.md"} {
		if reject.MatchString(url) {
			t.Fatalf("ordinary permitted URL rejected: %q", url)
		}
	}
}
