package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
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
	case "shell":
		p.Dir, p.Host = a.Dir, a.Host
		if a.Env != nil {
			if err := json.Unmarshal(a.Env, &p.Env); err != nil {
				return "", "", err
			}
		}
		return "shell", a.Command, nil
	case "shell_output", "shell_stop", "recall", "ask_human", "show_visual", "canvas_remove":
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
func (l *live) permit(ctx context.Context, call codex.Item, read func(string) (string, bool)) (string, error) {
	p := Pending{ID: rand.Text(), Tool: call.Name, Summary: short(call.Arguments)}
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
	if action == "shell" {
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
