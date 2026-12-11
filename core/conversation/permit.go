package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

func target(call codex.Item, p *Pending) (string, string, error) {
	if name, ok := strings.CutPrefix(call.Name, "mcp__"); ok {
		server, tool, _ := strings.Cut(name, "__")
		return "mcp", server + "/" + tool, nil
	}
	var a struct {
		Path, Command, URL, Dir string
		Host                    bool
		Env                     json.RawMessage
	}
	if err := json.Unmarshal([]byte(call.Arguments), &a); err != nil {
		return "", "", err
	}
	switch call.Name {
	case "read", "search":
		return "read", cmp.Or(a.Path, "."), nil
	case "write", "edit":
		return "write", a.Path, nil
	case "shell", "terminal_run":
		return "shell", a.Command, shellAsk(call.Name, a.Dir, a.Host, a.Env, p)
	case "shell_output", "shell_stop", "recall", "ask_human", "show_visual", "canvas_remove", "terminal_read":
		return "", "", nil
	case "canvas_put":
		if a.Path == "" {
			return "", "", nil
		}
		return "read", a.Path, nil
	case "web_search":
		return "web", call.Name, nil
	case "web_read":
		u, err := url.Parse(a.URL)
		if err != nil || u.Hostname() == "" {
			return "", "", errors.New("올바른 웹 주소가 필요함")
		}
		host, err := permission.NormalizeHost(u.Hostname())
		return "web", host, err
	}
	return "theora", call.Name, nil
}

// shellAsk fills a shell call's ask. The person's terminal runs outside the sandbox,
// so a terminal command is judged as a host shell; terminalAsk gives its folder.
func shellAsk(tool, dir string, host bool, env json.RawMessage, p *Pending) error {
	p.Dir, p.Host = dir, host || tool == "terminal_run"
	if env == nil {
		return nil
	}
	return json.Unmarshal(env, &p.Env)
}

func (l *live) permit(ctx context.Context, call codex.Item, read func(string) (string, bool)) (string, error) {
	p := Pending{ID: rand.Text(), Tool: call.Name, arguments: call.Arguments}
	l.exec.selected = nil
	l.exec.callCtx = ctx
	l.exec.closeBox(false)
	action, t, err := target(call, &p)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if action == "" {
		return "", nil
	}
	p.Action, p.Target = action, t
	if call.Name == "terminal_run" {
		if err := l.terminalAsk(&p, call.Arguments); err != nil {
			return "error: " + err.Error(), nil
		}
	}
	if call.Name == "shell" {
		p.Dir = shellDirectory(l.c.Repo, p.Dir)
		if read != nil {
			out, err := readShell(t, sandbox.ShellName, p.Dir, func(path string) (string, bool, error) {
				r := Pending{ID: rand.Text(), Action: "read", Tool: "read", Target: path, Summary: short(path)}
				if out, err := l.permitCall(ctx, r); out != "" || err != nil {
					return out, true, err
				}
				if err := ctx.Err(); err != nil {
					return "", true, err
				}
				out, failed := read(path)
				return out, failed, nil
			})
			if out != "" || err != nil {
				return out, err
			}
		}
	}
	if call.Name == "task_add" {
		return l.permitTask(ctx, p, json.RawMessage(call.Arguments))
	}
	if p.Action == "mcp" {
		return l.permitMCP(ctx, p, json.RawMessage(call.Arguments))
	}
	return l.permitCall(ctx, p)
}

// askTools say what an asked tool call does. An MCP call is named by its action.
var askTools = map[string]string{
	"read": "파일 읽기", "search": "파일 찾기", "write": "파일 쓰기", "edit": "파일 편집", "shell": "셸",
	"network": "네트워크", "web_read": "웹 읽기", "web_search": "웹 검색", "mcp": "MCP",
	"task_add": "Task 등록", "task_run": "Task 다시 실행", "task_stop": "Task 멈춤", "task_status": "Task 상태 보기",
	"task_record": "Task 기록 읽기", "tell": "Task에 말 전하기", "todo": "할 일 목록 바꾸기",
	"canvas_put": "캔버스에 넣을 파일 읽기", "terminal_run": "터미널에 명령 입력",
}

// askLabels name the harness tools' arguments on a permission card, in the
// order the card lists them.
var askLabels = []struct{ key, label string }{
	{"path", "경로"}, {"url", "주소"}, {"query", "검색어"}, {"question", "질문"},
	{"pattern", "찾을 정규식"}, {"glob", "파일 범위"}, {"reason", "이유"}, {"text", "전할 말"},
	{"old", "바꿀 부분"}, {"new", "바꿀 내용"}, {"content", "내용"}, {"items", "할 일"},
	{"name", "캔버스 화면 이름"}, {"tab", "터미널 탭"}, {"command", "명령"},
}

// describe fills a permission ask's Name, which its card, record, conversation
// list row and phone notice show, and turns the model's arguments into Summary
// lines of "name: value" so the person reads what the call does, not its JSON.
// An MCP tool's arguments keep their own names. A Task registration shows its
// specification and a shell ask its command instead.
func (l *live) describe(p *Pending) {
	name := cmp.Or(askTools[p.Tool], askTools[p.Action], p.Tool)
	var args map[string]json.RawMessage
	argsErr := json.Unmarshal([]byte(cmp.Or(p.arguments, "{}")), &args)
	var id string
	switch {
	case p.Spec != nil:
		p.Name = name + " · " + p.Spec.Title
		return
	case p.Action == "theora":
		p.Name = name
		if json.Unmarshal(args["id"], &id) == nil {
			p.Name += " · " + l.taskName(id)
			delete(args, "id")
		}
	case p.Target == p.Tool:
		p.Name = name
	default:
		p.Name = name + " " + short(p.Target)
	}
	// A shell card shows its command and its own fields, not the arguments. A terminal
	// command also names its tab.
	if p.arguments == "" || p.Tool == "shell" {
		return
	}
	if argsErr != nil {
		p.Summary = short(p.arguments)
		return
	}
	var lines []string
	line := func(key, label string) {
		value := string(args[key])
		var text string
		if json.Unmarshal(args[key], &text) == nil {
			value = text
		}
		lines = append(lines, label+": "+short(value))
		delete(args, key)
	}
	if p.Action != "mcp" {
		for _, a := range askLabels {
			if _, ok := args[a.key]; ok {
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
		return id + " (없는 Task)"
	case err != nil:
		return id + " (제목을 읽지 못함: " + err.Error() + ")"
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

func (l *live) permitTask(ctx context.Context, p Pending, args json.RawMessage) (string, error) {
	l.approvedTask = nil
	a, err := parseTask(args)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if err := l.previewTask(ctx, &p, &a); err != nil {
		return "error: " + err.Error(), nil
	}
	if out, err := l.permitCall(ctx, p); out != "" || err != nil {
		return out, err
	}
	if err := l.confirmTaskContract(ctx, p, a.Task); err != nil {
		return "error: " + err.Error(), nil
	}
	l.approvedTask = &a
	return "", nil
}

func (l *live) previewTask(ctx context.Context, p *Pending, a *taskArgs) error {
	path := cmp.Or(a.Repo, l.c.Repo)
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.c.Repo, path)
	}
	root, branch, err := l.resolveProject(ctx, path)
	if err != nil {
		return err
	}
	a.Repo = root
	for i, path := range a.DenyRead {
		if !filepath.IsAbs(path) {
			a.DenyRead[i] = filepath.Join(root, path)
		}
	}
	if branch == "" {
		protected, err := l.protectedPaths(root)
		if err != nil {
			return err
		}
		if len(protected) != 0 {
			return errors.New("프로젝트 안에 보호 경로가 있어 저장소를 만들 수 없음 (예: " + protected[0] + ")")
		}
		p.RepoInit, err = a.PlanRepoInit(ctx)
		if err != nil {
			return err
		}
	}
	if err := a.Prepare(ctx, func(path string) ([]byte, error) { return l.readDesign(ctx, path) }, p.RepoInit != nil); err != nil {
		return err
	}
	if err := p.loadTaskContract(ctx, a.Task); err != nil {
		return err
	}
	if err := p.loadTaskDefinition(ctx, a.Task); err != nil {
		return err
	}
	if err := l.reviewDesign(ctx, a); err != nil {
		return err
	}
	p.Spec, p.Words = &a.Task, a.Words
	return nil
}

func (p *Pending) loadTaskContract(ctx context.Context, a taskloop.Task) error {
	var err error
	if p.RepoInit != nil {
		p.ContractName, p.ContractText, p.contractID, err = localContract(a.Repo)
	} else {
		p.ContractName, p.contractID, err = gitops.RegularTreeFile(ctx, a.Repo, "refs/heads/"+a.Base, contractNames...)
		if err == nil && p.ContractName != "" {
			p.ContractText, err = contractPreview(ctx, a.Repo, p.contractID)
		}
	}
	if err == nil && p.ContractName == "" {
		location, action := "base "+a.Base, "AGENTS.md로 base에 커밋한 뒤"
		if p.RepoInit != nil {
			location, action = "폴더 루트", "AGENTS.md로 폴더 루트에 작성한 뒤"
		}
		err = fmt.Errorf("%s에 프로젝트 계약(AGENTS.md 또는 CLAUDE.md)이 없음. 사람과 계약(언어, 구조, 빌드·검사 명령, 코드 스타일, 관례)을 정해 %s 다시 등록", location, action)
	}
	return err
}

func (p *Pending) loadTaskDefinition(ctx context.Context, a taskloop.Task) error {
	var err error
	p.GateText, err = a.ReadGateDefinition(ctx, p.RepoInit != nil)
	return err
}

func (p Pending) confirmTaskDefinition(ctx context.Context, a taskloop.Task) error {
	text, err := a.ReadGateDefinition(ctx, p.RepoInit != nil)
	if err != nil || text != p.GateText {
		const message = "승인 대기 중 검사 정의가 바뀜. 확인한 뒤 다시 등록"
		if err != nil {
			return fmt.Errorf("%s: %w", message, err)
		}
		return errors.New(message)
	}
	return nil
}

func (l *live) confirmTaskContract(ctx context.Context, p Pending, a taskloop.Task) error {
	if p.RepoInit != nil {
		name, _, id, err := localContract(a.Repo)
		if err != nil {
			return err
		}
		if name != p.ContractName || id != p.contractID {
			return errors.New("승인 대기 중 폴더의 프로젝트 계약이 바뀜. 확인한 뒤 다시 등록")
		}
		if err := p.confirmTaskDefinition(ctx, a); err != nil {
			return err
		}
		if a.Repo == l.c.Repo {
			if err := l.backupTurn(ctx); err != nil {
				return err
			}
		}
		l.projects.Lock()
		defer l.projects.Unlock()
		if err := p.RepoInit.Create(ctx); err != nil {
			return err
		}
		name, _, err = gitops.RegularTreeFile(ctx, a.Repo, "refs/heads/"+a.Base, p.ContractName)
		if err == nil && name == "" {
			return fmt.Errorf("첫 커밋에 프로젝트 계약 파일이 없음 (%s). Git 제외 규칙을 확인하고 계약을 커밋한 뒤 다시 등록", p.ContractName)
		}
		if err != nil {
			return err
		}
		_, err = a.ReadGateDefinition(ctx, false)
		return err
	}
	name, id, err := gitops.RegularTreeFile(ctx, a.Repo, "refs/heads/"+a.Base, contractNames...)
	if err != nil {
		return err
	}
	if name != p.ContractName || id != p.contractID {
		return errors.New("승인 대기 중 base의 프로젝트 계약이 바뀜. 확인한 뒤 다시 등록")
	}
	return p.confirmTaskDefinition(ctx, a)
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
	if errors.Is(err, errWords) {
		return "error: " + err.Error(), nil
	}
	return out, err
}

func (l *live) authorize(ctx context.Context, p Pending) (string, error) {
	mode := l.currentMode()
	d, err := l.decision(p, mode)
	if err != nil {
		return "", err
	}
	judged := d.Effect == "judge"
	d, err = l.reviewDecision(ctx, p, d, mode)
	if err != nil {
		return "", err
	}
	if d.Effect == "deny" {
		return "error: " + cmp.Or(d.Reason, "권한 규칙으로 거부됨"), nil
	}
	if d.Effect == "ask" {
		if out, err := l.confirmDecision(ctx, p, d, mode); err != nil || out != "" {
			return out, err
		}
	}
	if judged && l.judgeDenials > 0 {
		l.judgeDenials, l.judgeChanged = 0, true
	}
	if p.Action != "shell" && p.Action != "write" {
		return "", nil
	}
	if err := l.exec.selectWorker(ctx, mode, p.Host || d.Outside); err != nil {
		return "error: " + err.Error(), nil
	}
	return "", nil
}

const boundaryChanged = "권한 또는 대상 경로가 바뀌어 거부됨"

func (l *live) confirmDecision(ctx context.Context, p Pending, d permission.Decision, mode string) (string, error) {
	p.Kind, p.Rule, p.Reason = "permission", d.Rule, d.Reason
	if out, err := l.ask(ctx, &p); err != nil || out != "" {
		return out, err
	}
	now, err := l.decision(p, mode)
	if err != nil {
		return "", err
	}
	if changedBoundary(d, now) {
		return "error: " + boundaryChanged, nil
	}
	return "", nil
}

func changedBoundary(before, after permission.Decision) bool {
	return after.Effect == "deny" || before.Outside != after.Outside || before.Path != after.Path
}

func (l *live) currentMode() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.mode
}

func (l *live) decision(p Pending, mode string) (permission.Decision, error) {
	if p.Action == "shell" {
		switch {
		case mode == "full" || mode == "auto" && p.Host:
			return permission.Decision{Effect: "judge"}, nil
		case p.Host:
			return permission.Decision{Effect: "ask", Reason: "샌드박스 밖: 네트워크·쓰기 제한 없음"}, nil
		case mode == "default":
			return permission.Decision{Effect: "read_only"}, nil
		default:
			return permission.Decision{Effect: "allow"}, nil
		}
	}
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return permission.Decision{}, err
	}
	return rules.Decide(l.c.Repo, mode, p.Action, p.Target), nil
}
