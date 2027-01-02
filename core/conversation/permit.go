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
	// What the other model does with the work handed to it is decided call by call.
	case "workspace_status", "conversation_read", "shell_output", "shell_stop", "recall", "ask_human", "plan", "show_visual", "canvas_remove", delegateTool, delegateRecordTool:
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
	case computerTool: // The window tells.
		return computerTool, "", nil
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
func (l *live) permit(ctx context.Context, asks []session.Ask) ([]session.ToolResult, error) {
	return l.permitFor(nil, ctx, asks)
}

func (l *live) permitFor(h *handover, ctx context.Context, asks []session.Ask) ([]session.ToolResult, error) {
	refused := make([]session.ToolResult, len(asks))
	for {
		began := l.bounds()
		l.under = began
		for i, a := range asks {
			if refused[i].Text != "" {
				continue
			}
			var err error
			refused[i], err = l.permitNow(h, ctx, a.Call, a.Aid)
			if err != nil || refused[i].Text != "" && a.Agent.ID != "" { // A native file call needs permission for every target.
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

// riskyDeleteLines is how many existing lines a file tool may delete at once before the conversation model is asked to look.
const riskyDeleteLines = 30

// holdRiskyDelete holds a work model's file change that deletes many existing lines after its permission was decided and
// before it runs. Unless the conversation model approved exactly this call and change with approve_change, it does not run and
// the work pauses. The next attempt goes through the person's permission again.
func (l *live) holdRiskyDelete(h *handover, ctx context.Context, call codex.Item, aid session.Aid, p Pending) bool {
	if h == nil || call.Name != "write" && call.Name != "edit" || aid.Change == nil {
		return false
	}
	change := aid.Change(ctx)
	if change == nil || change.Deleted < riskyDeleteLines {
		return false
	}
	if h.takeApproved(call, p.Target, *change) {
		return false
	}
	h.holdRisk(&heldChange{tool: call.Name, args: call.Arguments, path: p.Target, changed: *change})
	return true
}

func (l *live) permitNow(h *handover, ctx context.Context, call codex.Item, aid session.Aid) (session.ToolResult, error) {
	p := Pending{ID: rand.Text(), Tool: call.Name, arguments: call.Arguments, change: aid.Change, agent: aid.Agent, under: &l.under}
	l.exec.callCtx = ctx
	l.permitting(call.CallID)
	action, t, err := l.target(call, &p)
	if err != nil {
		return l.step.permissionResult("error: "+err.Error(), nil)
	}
	only := l.under.only
	if only != nil && !only.runs(call.Name, action, aid.Agent.ID) {
		return l.step.permissionResult(l.step.blocked("error: "+only.refusal.Error(), nil))
	}
	if action == "" {
		return session.ToolResult{}, nil
	}
	p.Action, p.Target = action, t
	if action == "shell" {
		return l.permitCommand(ctx, p, aid)
	}
	out, err := l.permitTool(ctx, p, json.RawMessage(p.arguments), only != nil)
	if err == nil && out == "" && action == "write" && l.holdRiskyDelete(h, ctx, call, aid, p) {
		out = "error: " + lang.Say("기존 줄을 많이 지우는 변경이라 실행 전에 보류했다. 대화 모델이 하네스 기록의 diff를 보고 결정한다. 이 변경만 허용하려면 continue와 approve_change=true를, 그만두려면 stop=true를 주고, approve_change 없이 계속하면 다시 점검한다.")
		l.step.blocked(out, nil)
	}
	return l.step.permissionResult(out, err)
}

func (s *Step) permissionResult(text string, err error) (session.ToolResult, error) {
	return session.ToolResult{Text: text, Failed: text != "", Denied: text != "" && s.Status == "blocked"}, err
}

func (l *live) permitCommand(ctx context.Context, p Pending, aid session.Aid) (session.ToolResult, error) {
	p.Dir = shellDirectory(l.c.Folder, p.Dir)
	effect := "allow"
	// A command that the file reader handles never reaches the shell judge.
	if l.under.mode == "full" && l.under.only == nil && (aid.Read == nil || shellReadParts(p.Target, sandbox.ShellName) == nil) {
		effect = "judge"
	}
	if out, err := l.priorDecline(ctx, &p, effect); err != nil || out != "" {
		return l.step.permissionResult(l.step.blocked(out, err))
	}
	if aid.Read != nil {
		out, err := readShell(p.Target, sandbox.ShellName, p.Dir, func(path string) (string, bool, error) {
			if p.fixed {
				return humanDenial(p.declined.Reason), true, nil
			}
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
			return session.ToolResult{Text: out, Denied: l.step.Status == "blocked"}, err
		}
	}
	if l.under.only != nil {
		return l.step.permissionResult(l.permitReading(ctx, p))
	}
	return l.step.permissionResult(l.permitShell(ctx, p))
}

func (l *live) permitTool(ctx context.Context, p Pending, args json.RawMessage, only bool) (string, error) {
	if workspaceControl(p.Tool) {
		return l.permitWorkspace(ctx, p, args)
	}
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
	case computerTool:
		return l.permitComputer(ctx, p)
	}
	if p.Action == "mcp" {
		p.fixed, p.once = only, l.merges(p.Target)
		return l.step.blocked(l.permitAsked(ctx, p, args))
	}
	return l.permitCall(ctx, p)
}

var askTools = map[string]func() string{
	"read":         func() string { return lang.Say("파일 읽기") },
	"search":       func() string { return lang.Say("파일 찾기") },
	"write":        func() string { return lang.Say("파일 쓰기") },
	"edit":         func() string { return lang.Say("파일 편집") },
	"shell":        func() string { return lang.Say("셸") },
	"network":      func() string { return lang.Say("네트워크") },
	"web_read":     func() string { return lang.Say("웹 읽기") },
	"web_search":   func() string { return lang.Say("웹 검색") },
	"mcp":          func() string { return lang.Say("MCP") },
	browserTool:    func() string { return lang.Say("브라우저") },
	computerTool:   func() string { return lang.Say("PC의 앱") },
	"task_add":     func() string { return lang.Say("Task 등록") },
	"task_run":     func() string { return lang.Say("Task 다시 실행") },
	"task_stop":    func() string { return lang.Say("Task 멈춤") },
	"task_status":  func() string { return lang.Say("Task 상태 보기") },
	"task_record":  func() string { return lang.Say("Task 기록 읽기") },
	"tell":         func() string { return lang.Say("Task에 말 전하기") },
	"todo":         func() string { return lang.Say("할 일 목록 바꾸기") },
	"schedule_add": func() string { return lang.Say("예약 만들기") },
	pushTool:       func() string { return lang.Say("올리기") },
	fetchTool:      func() string { return lang.Say("원격의 커밋 읽기") },
	"canvas_put":   func() string { return lang.Say("캔버스에 넣을 파일 읽기") },
	"past":         func() string { return lang.Say("다른 프로젝트의 지난 대화 찾기") },
}

// An MCP call is named by its action.
func (p *Pending) toolName() string {
	if name := workspaceName(p.Tool); name != "" {
		return name
	}
	if name := askTools[p.Tool]; name != nil {
		return name()
	}
	if name := askTools[p.Action]; name != nil {
		return name()
	}
	return p.Tool
}

func (p *Pending) title() string {
	return p.toolName() + " " + store.Line(p.Target, 140)
}

// describe fills a permission ask's Name, which its card, record, conversation
// list row and phone notice show, and turns the model's arguments into Summary
// lines of "name: value" so the person reads what the call does, not its JSON.
// An MCP tool's arguments keep their own names. A Task registration shows its
// specification and a shell ask its command instead.
func (l *live) describe(p *Pending) {
	if p.why != nil {
		p.Reason = p.why.Error()
	}
	name := p.toolName()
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
			p.Name = name + " · " + lang.Say("%s 외 %d개", p.Tasks[0].Spec.Title, more)
		}
		for i, r := range p.Tasks {
			if r.refused != nil {
				p.Tasks[i].Refused = r.refused.Error()
			}
		}
		return
	case p.does != "":
		p.Name, p.Summary = name, strings.TrimSpace(p.does+"\n\n"+p.Summary)
	case p.Action == "theora":
		p.Name = name
		if json.Unmarshal(args["id"], &id) == nil {
			p.about = l.taskName(id)
			p.Name += " · " + p.about
			delete(args, "id")
		}
	case p.Target == p.Tool || p.Tool == "past": // where the records are says nothing of what is looked for
		p.Name = name
	default:
		p.Name = p.title()
	}
	if p.arguments == "" {
		return
	}
	if argsErr != nil {
		p.Summary = store.Cut(p.arguments, 140)
		return
	}
	p.summarize(args)
}

// summarize writes the arguments a card has no other place for.
func (p *Pending) summarize(args map[string]json.RawMessage) {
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
		// askLabels name the harness tools' arguments on a permission card, in the
		// order the card lists them.
		askLabels := []struct {
			key   string
			label string
		}{
			{"path", lang.Say("경로")}, {"url", lang.Say("주소")}, {"query", lang.Say("검색어")}, {"question", lang.Say("질문")},
			{"pattern", lang.Say("찾을 정규식")}, {"glob", lang.Say("파일 범위")}, {"text", lang.Say("전할 말")},
			{"read_id", lang.Say("원본 읽기 번호")}, {"patch", lang.Say("줄별 변경")}, {"edits", lang.Say("교체 목록")}, {"old", lang.Say("바꿀 부분")}, {"new", lang.Say("바꿀 내용")}, {"content", lang.Say("내용")}, {"items", lang.Say("할 일")},
			{"name", lang.Say("캔버스 화면 이름")}, {"timeout_seconds", lang.Say("시간 제한(초)")}, {"background", lang.Say("뒤에서 실행")},
			{"from", lang.Say("이 날부터")}, {"to", lang.Say("이 날까지")}, {"other_projects", lang.Say("다른 프로젝트까지")},
		}

		for _, a := range askLabels {
			if string(args[a.key]) == "true" {
				lines = append(lines, a.label)
				delete(args, a.key)
			} else if _, ok := args[a.key]; ok {
				line(a.key, a.label)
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
		return lang.Say("%s (없는 Task)", id)
	case err != nil:
		return lang.Say("%s (제목을 읽지 못함: %w)", id, err)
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
	if d.Effect != "deny" {
		if out, err := l.priorDecline(ctx, &p, d.Effect); out != "" || err != nil {
			return out, err
		}
	}
	return l.authorizeDecision(ctx, p, d, mode)
}

func (l *live) authorizeDecision(ctx context.Context, p Pending, d permission.Decision, mode string) (string, error) {
	if p.fixed && d.Effect != "deny" {
		d.Effect, d.Fixed, d.Reason = "ask", true, p.why
	}
	if d.Effect == "ask" || d.Effect == "judge" {
		if kept, err := l.kept(l.c, p); err != nil {
			return "", err
		} else if kept != nil && !d.Fixed {
			d.Effect = "allow"
		}
	}
	l.locate(&p, d)
	d, err := l.reviewDecision(ctx, p, d, mode)
	if err != nil {
		return "", err
	}
	if d.Effect == "deny" {
		return "error: " + cmp.Or(d.Reason, lang.Errorf("권한 규칙으로 거부됨")).Error(), nil
	}
	if d.Effect == "ask" {
		if out, err := l.confirmDecision(ctx, p, d, mode); err != nil || out != "" {
			return out, err
		}
	}
	return l.keepFirst(ctx, p)
}

var errBoundaryChanged = lang.Errorf("권한 또는 대상 경로가 바뀌어 거부됨")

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
	d := rules.Decide(placeOf(l.c), mode, p.Action, p.ruled())
	if workspaceControl(p.Tool) && d.Effect != "deny" {
		if p.once {
			d.Effect, d.Fixed = "ask", true
		} else if mode == "default" {
			d.Effect = "ask"
		} else {
			d.Effect = "allow"
		}
	}
	return d, nil
}

// ruled is what a rule names the call by: a tool of Theora's, whatever it works on, and otherwise the target.
func (p Pending) ruled() string {
	if p.Action == "theora" {
		return p.Tool
	}
	return p.Target
}
