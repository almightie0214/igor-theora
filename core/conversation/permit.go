package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) target(call codex.Item, p *Pending) (string, string, error) {
	if name, ok := strings.CutPrefix(call.Name, "mcp__"); ok {
		server, tool, _ := strings.Cut(name, "__")
		return "mcp", server + "/" + tool, nil
	}
	var a struct {
		Path, Command, URL, Dir, Stdin string
		Env                            map[string]string
		Others                         bool `json:"other_projects"`
		Writes                         bool
	}
	if err := json.Unmarshal([]byte(call.Arguments), &a); err != nil {
		return "", "", err
	}
	switch call.Name {
	case "read", "search":
		return "read", cmp.Or(a.Path, "."), nil
	case "write", "edit":
		return "write", a.Path, nil
	case "shell":
		p.Dir, p.Stdin, p.Env, p.writes = a.Dir, a.Stdin, a.Env, a.Writes
		return "shell", a.Command, nil
	case "shell_output", "shell_stop", "recall", "ask_human", "plan", "show_visual", "canvas_remove":
		return "", "", nil
	case "canvas_put":
		if a.Path == "" {
			return "", "", nil
		}
		return "read", a.Path, nil
	case "past":
		if !a.Others {
			return "", "", nil
		}
		return "read", e.recordsDir(), nil
	case "web_search":
		return "web", call.Name, nil
	case browserTool: // What it is about, only the page tells.
		return browserTool, "", nil
	case "web_read":
		host, err := hostOf(a.URL)
		return "web", host, err
	}
	return "theora", call.Name, nil
}

func hostOf(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return "", lang.Errorf("올바른 웹 주소가 필요함")
	}
	return permission.NormalizeHost(u.Hostname())
}

// permit decides about every tool call, and gives the refusals of those that run together, empty for one that may. The judge,
// the person and a backup take their time, and the person may hold the conversation to something else meanwhile. What was let
// run before that is decided again.
func (l *live) permit(ctx context.Context, asks []session.Ask) ([]string, error) {
	refused := make([]string, len(asks))
	for {
		began := l.bounds()
		l.under = began
		for i, a := range asks {
			if refused[i] != "" {
				continue
			}
			var err error
			refused[i], err = l.permitNow(ctx, a.Call, a.Aid)
			if err != nil || refused[i] != "" && a.Agent.ID != "" { // An agent asks once for all the files that it changes.
				return refused, err
			}
		}
		if a := asks[0]; a.Agent.ID != "" && a.Call.Name != "read" { // What Theora runs itself does so where it changes something.
			if err := l.backupTurn(ctx); err != nil {
				return nil, err
			}
		}
		// The person's answer counts under what holds when they give it, for the call that they answered.
		if l.stillLet() == nil && (len(asks) == 1 || l.under == began) {
			return refused, nil
		}
	}
}

func (l *live) permitNow(ctx context.Context, call codex.Item, aid session.Aid) (string, error) {
	p := Pending{ID: rand.Text(), Tool: call.Name, arguments: call.Arguments, change: aid.Change, agent: aid.Agent, under: &l.under}
	l.exec.callCtx = ctx
	l.permitting(call.CallID)
	action, t, err := l.target(call, &p)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	only := l.under.only
	if only != nil && !only.runs(call.Name, action, aid.Agent.ID) {
		return l.step.blocked(only.refusal, nil)
	}
	if action == "" {
		return "", nil
	}
	p.Action, p.Target = action, t
	if action == "shell" {
		p.Dir = shellDirectory(l.c.Folder, p.Dir)
		if aid.Read != nil {
			out, err := readShell(t, sandbox.ShellName, p.Dir, func(path string) (string, bool, error) {
				r := Pending{ID: rand.Text(), Action: "read", Tool: "read", Target: path, Summary: store.Cut(path, 140)}
				if out, err := l.permitCall(ctx, r); out != "" || err != nil {
					return out, true, err
				}
				if err := ctx.Err(); err != nil {
					return "", true, err
				}
				out, failed := aid.Read(path)
				return out, failed, nil
			})
			if out != "" || err != nil {
				return out, err
			}
		}
		if only != nil {
			return l.permitReading(ctx, p)
		}
		return l.permitShell(ctx, p)
	}
	return l.permitTool(ctx, p, json.RawMessage(p.arguments), only != nil)
}

func (l *live) permitTool(ctx context.Context, p Pending, args json.RawMessage, only bool) (string, error) {
	switch p.Tool {
	case "task_add":
		return l.permitTasks(ctx, p, args)
	case "schedule_add":
		return l.permitSchedule(ctx, p, args)
	case pushTool:
		return l.permitPush(ctx, p)
	case fetchTool:
		return l.permitFetch(ctx, p)
	case browserTool:
		return l.permitBrowse(ctx, p)
	}
	if p.Action == "mcp" {
		p.fixed, p.once = only, l.merges(p.Target)
		return l.step.blocked(l.permitAsked(ctx, p, fingerprint(p.Target, sameArguments(args)), args))
	}
	return l.permitCall(ctx, p)
}

// askTools say what an asked tool call does. An MCP call is named by its action.
var askTools = map[string]*lang.Text{
	"read": lang.Textf("파일 읽기"), "search": lang.Textf("파일 찾기"), "write": lang.Textf("파일 쓰기"), "edit": lang.Textf("파일 편집"), "shell": lang.Textf("셸"),
	"network": lang.Textf("네트워크"), "web_read": lang.Textf("웹 읽기"), "web_search": lang.Textf("웹 검색"), "mcp": lang.Textf("MCP"), browserTool: lang.Textf("브라우저"),
	"task_add": lang.Textf("Task 등록"), "task_run": lang.Textf("Task 다시 실행"), "task_stop": lang.Textf("Task 멈춤"), "task_status": lang.Textf("Task 상태 보기"),
	"task_record": lang.Textf("Task 기록 읽기"), "tell": lang.Textf("Task에 말 전하기"), "todo": lang.Textf("할 일 목록 바꾸기"),
	"schedule_add": lang.Textf("예약 만들기"), pushTool: lang.Textf("올리기"), fetchTool: lang.Textf("원격의 커밋 읽기"),
	"canvas_put": lang.Textf("캔버스에 넣을 파일 읽기"), "past": lang.Textf("다른 프로젝트의 지난 대화 찾기"),
}

// askLabels name the harness tools' arguments on a permission card, in the
// order the card lists them.
var askLabels = []struct {
	key   string
	label *lang.Text
}{
	{"path", lang.Textf("경로")}, {"url", lang.Textf("주소")}, {"query", lang.Textf("검색어")}, {"question", lang.Textf("질문")},
	{"pattern", lang.Textf("찾을 정규식")}, {"glob", lang.Textf("파일 범위")}, {"text", lang.Textf("전할 말")},
	{"read_id", lang.Textf("원본 읽기 번호")}, {"patch", lang.Textf("줄별 변경")}, {"edits", lang.Textf("교체 목록")}, {"old", lang.Textf("바꿀 부분")}, {"new", lang.Textf("바꿀 내용")}, {"content", lang.Textf("내용")}, {"items", lang.Textf("할 일")},
	{"name", lang.Textf("캔버스 화면 이름")}, {"timeout_seconds", lang.Textf("시간 제한(초)")}, {"background", lang.Textf("뒤에서 실행")},
	{"from", lang.Textf("이 날부터")}, {"to", lang.Textf("이 날까지")}, {"other_projects", lang.Textf("다른 프로젝트까지")},
}

func (p *Pending) toolName(l lang.Language) string {
	return cmp.Or(cmp.Or(askTools[p.Tool], askTools[p.Action]).In(l), p.Tool)
}

func (p *Pending) title(l lang.Language) string {
	return p.toolName(l) + " " + store.Line(p.Target, 140)
}

// describe fills a permission ask's Name, which its card, record, conversation
// list row and phone notice show, and turns the model's arguments into Summary
// lines of "name: value" so the person reads what the call does, not its JSON.
// An MCP tool's arguments keep their own names. A Task registration shows its
// specification and a shell ask its command instead.
func (l *live) describe(p *Pending) {
	language := l.language()
	p.Reason = p.why.In(language)
	name := p.toolName(language)
	var args map[string]json.RawMessage
	argsErr := json.Unmarshal([]byte(cmp.Or(p.arguments, "{}")), &args)
	var id string
	switch {
	case p.Schedule != nil:
		p.Name = name + " · " + p.Schedule.Name
		return
	case len(p.Tasks) > 0:
		p.Name = name + " · " + p.Tasks[0].Spec.Title
		if more := len(p.Tasks) - 1; more > 0 {
			p.Name = name + " · " + language.Say("%s 외 %d개", p.Tasks[0].Spec.Title, more)
		}
		for i, r := range p.Tasks {
			if r.refused != nil {
				p.Tasks[i].Refused = language.Error(r.refused)
			}
		}
		return
	case p.does != nil:
		p.Name, p.Summary = name, strings.TrimSpace(p.does.In(language)+"\n\n"+p.Summary)
	case p.Action == "theora":
		p.Name = name
		if json.Unmarshal(args["id"], &id) == nil {
			p.Name += " · " + l.taskName(id)
			delete(args, "id")
		}
	case p.Target == p.Tool || p.Tool == "past": // where the records are says nothing of what is looked for
		p.Name = name
	default:
		p.Name = p.title(language)
	}
	if p.arguments == "" {
		return
	}
	if argsErr != nil {
		p.Summary = store.Cut(p.arguments, 140)
		return
	}
	p.summarize(language, args)
}

// summarize writes the arguments a card has no other place for.
func (p *Pending) summarize(language lang.Language, args map[string]json.RawMessage) {
	if p.Action == "shell" {
		args = p.shellArguments()
		for _, key := range []string{"command", "stdin", "env"} {
			delete(args, key)
		}
	}
	var lines []string
	line := func(key, label string) {
		value := string(args[key])
		var text string
		if json.Unmarshal(args[key], &text) == nil {
			value = text
		}
		if p.Action != "shell" { // A command is allowed by all of it.
			value = store.Cut(value, 140)
		}
		lines = append(lines, label+": "+value)
		delete(args, key)
	}
	if p.Action != "mcp" {
		for _, a := range askLabels {
			if string(args[a.key]) == "true" {
				lines = append(lines, a.label.In(language))
				delete(args, a.key)
			} else if _, ok := args[a.key]; ok {
				line(a.key, a.label.In(language))
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(args)) {
		line(key, key)
	}
	p.Summary = strings.Join(lines, "\n")
}

func (l *live) taskName(id string) string {
	title, err := l.Store.TaskTitle(id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return l.language().Say("%s (없는 Task)", id)
	case err != nil:
		return l.language().Say("%s (제목을 읽지 못함: %w)", id, err)
	}
	return strings.TrimSpace(id + " " + title)
}

func shellDirectory(project, dir string) string {
	if dir == "" {
		return project
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	dir = project + string(filepath.Separator) + dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

func (l *live) readDesign(ctx context.Context, path string) ([]byte, error) {
	p := Pending{ID: rand.Text(), Action: "read", Tool: "read", Target: path, Summary: path}
	out, err := l.authorize(ctx, p)
	if err != nil {
		return nil, err
	}
	if out != "" {
		return nil, errors.New(strings.TrimPrefix(out, "error: "))
	}
	return l.exec.ReadFile(path, 0)
}

func (l *live) permitCall(ctx context.Context, p Pending) (string, error) {
	out, err := l.authorize(ctx, p)
	if errors.Is(err, errWords) || errors.Is(err, errAlone) {
		out, err = "error: "+err.Error(), nil
	}
	return l.step.blocked(out, err)
}

func (l *live) authorize(ctx context.Context, p Pending) (string, error) {
	mode := l.currentMode()
	d, err := l.decision(p, mode)
	if err != nil {
		return "", err
	}
	if d.Effect == "ask" || d.Effect == "judge" {
		if kept, err := l.kept(l.c, p); err != nil || kept != nil && !d.Fixed {
			return "", err
		}
	}
	judged := d.Effect == "judge"
	d, err = l.reviewDecision(ctx, p, d, mode)
	if err != nil {
		return "", err
	}
	if d.Effect == "deny" {
		return "error: " + cmp.Or(d.Reason, lang.Textf("권한 규칙으로 거부됨")).Error(), nil
	}
	if d.Effect == "ask" {
		if out, err := l.confirmDecision(ctx, p, d, mode); err != nil || out != "" {
			return out, err
		}
	}
	if judged && l.judgeDenials > 0 {
		l.judgeDenials, l.judgeChanged = 0, true
	}
	return "", nil
}

var errBoundaryChanged = lang.Textf("권한 또는 대상 경로가 바뀌어 거부됨")

func (l *live) confirmDecision(ctx context.Context, p Pending, d permission.Decision, mode string) (string, error) {
	p.Kind, p.Rule, p.why, p.fixed, p.Judge = "permission", d.Rule, d.Reason, d.Fixed, l.step.Judge
	if out, err := l.ask(ctx, &p); err != nil || out != "" {
		return out, err
	}
	now, err := l.decision(p, mode)
	if err != nil {
		return "", err
	}
	if changedBoundary(d, now) {
		return "error: " + errBoundaryChanged.Error(), nil
	}
	return "", nil
}

func changedBoundary(before, after permission.Decision) bool {
	return after.Effect == "deny" || before.Outside != after.Outside || before.Path != after.Path
}

func (l *live) currentMode() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.modeLocked()
}

// modeLocked is the mode that the person chose. While they are not there the judge looks at what they would be asked.
func (l *live) modeLocked() string {
	if l.held != nil {
		return "auto"
	}
	return l.mode
}

func (l *live) decision(p Pending, mode string) (permission.Decision, error) {
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return permission.Decision{}, err
	}
	return rules.Decide(placeOf(l.c), mode, p.Action, p.ruled()), nil
}

// ruled is what a rule names the call by: a tool of Theora's, whatever it works on, and otherwise the target.
func (p Pending) ruled() string {
	if p.Action == "theora" {
		return p.Tool
	}
	return p.Target
}
