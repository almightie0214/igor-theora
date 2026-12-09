package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/permission"
)

func target(call codex.Item, p *Pending) (string, string, error) {
	if name, ok := strings.CutPrefix(call.Name, "mcp__"); ok {
		server, tool, _ := strings.Cut(name, "__")
		return "mcp", server + "/" + tool, nil
	}
	var a struct {
		Path, Command, URL, Dir string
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
		p.Dir = a.Dir
		if a.Env != nil {
			if err := json.Unmarshal(a.Env, &p.Env); err != nil {
				return "", "", err
			}
		}
		return "shell", a.Command, nil
	case "shell_output", "shell_stop", "recall", "ask_human":
		return "", "", nil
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
func (l *live) permit(ctx context.Context, call codex.Item) (string, error) {
	p := Pending{ID: rand.Text(), Tool: call.Name, Summary: short(call.Arguments)}
	l.exec.next = ""
	action, t, err := target(call, &p)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if action == "" {
		return "", nil
	}
	p.Action, p.Target = action, t
	if call.Name == "task_add" {
		l.approvedTask = nil
		a, err := parseTask(l.c.Repo, []byte(call.Arguments))
		if err != nil {
			return "error: " + err.Error(), nil
		}
		if err := a.Prepare(ctx, func(path string) ([]byte, error) {
			return l.readDesign(ctx, path)
		}); err != nil {
			return "error: " + err.Error(), nil
		}
		if err := l.reviewDesign(ctx, &a, &p); err != nil {
			return "error: " + err.Error(), nil
		}
		p.Spec, p.Words = &a.Task, a.Words
		out, err := l.permitCall(ctx, p)
		if out == "" && err == nil {
			name, blob, err := contractEntry(ctx, a.Repo, a.Base)
			if err != nil {
				return "error: " + err.Error(), nil
			}
			if name != p.ContractName || blob != p.contractBlob {
				return "error: 승인 대기 중 base의 프로젝트 계약이 바뀜. 확인한 뒤 다시 등록", nil
			}
			l.approvedTask = &a
		}
		return out, err
	}
	return l.permitCall(ctx, p)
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
	d, boxed, err := l.decision(p)
	if err != nil {
		return "", err
	}
	switch d.Effect {
	case "allow":
		return "", nil
	case "deny":
		return "error: 권한 규칙으로 거부됨", nil
	}
	if boxed {
		err := l.exec.openBox()
		if err == nil {
			l.exec.next = d.Reason
			return "", nil
		}
		// Only this command waits for the person; the card says why the sandbox failed.
		d.Reason += " · 샌드박스를 띄우지 못함: " + err.Error()
	}
	p.Kind, p.Rule, p.Reason = "permission", d.Rule, d.Reason
	out, err := l.ask(ctx, &p)
	if err != nil || out != "" {
		return out, err
	}
	// The filesystem and rules may change while the person is deciding.
	d, _, err = l.decision(p)
	if d.Effect == "deny" {
		return "error: 권한 규칙으로 거부됨", nil
	}
	return "", err
}

// decision also says whether a shell command the rules cannot judge runs in the sandbox
// instead of asking: only in auto mode, and never with model-supplied environment variables.
func (l *live) decision(p Pending) (permission.Decision, bool, error) {
	l.mu.Lock()
	mode := l.mode
	l.mu.Unlock()
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return permission.Decision{}, false, err
	}
	if p.Action != "shell" {
		return rules.Decide(l.c.Repo, mode, p.Action, p.Target), false, nil
	}
	d := rules.DecideShell(l.c.Repo, mode, p.Target, p.Dir)
	if len(p.Env) > 0 && d.Effect != "deny" {
		d = permission.Decision{Effect: "ask", Reason: "모델이 준 환경 변수"}
	}
	return d, d.Unjudged && mode == "auto", nil
}
