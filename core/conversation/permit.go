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
	l.exec.selected = nil
	action, t, err := target(call, &p)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if action == "" {
		return "", nil
	}
	p.Action, p.Target = action, t
	if action == "shell" && p.Dir == "" {
		p.Dir = l.c.Repo
	}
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
	if p.Action == "mcp" {
		return l.permitMCP(ctx, p, json.RawMessage(call.Arguments))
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
	d, _, err := l.decision(p)
	if err != nil {
		return "", err
	}
	if d.Effect == "deny" {
		return "error: 권한 규칙으로 거부됨", nil
	}
	if d.Effect == "ask" {
		p.Kind, p.Rule, p.Reason = "permission", d.Rule, d.Reason
		out, err := l.ask(ctx, &p)
		if err != nil || out != "" {
			return out, err
		}
		// Recheck restrictions and the execution boundary after a human wait.
		now, _, err := l.decision(p)
		if err != nil {
			return "", err
		}
		if now.Effect == "deny" || now.Outside != d.Outside {
			return "error: 권한 또는 대상 경로가 바뀌어 거부됨", nil
		}
	}
	if p.Action == "shell" || p.Action == "write" {
		if p.Host || d.Outside {
			l.exec.selected = l.exec.Worker
			return "", nil
		}
		if err := l.exec.selectBox(ctx); err != nil {
			return "error: " + err.Error(), nil
		}
	}
	return "", nil
}

func (l *live) decision(p Pending) (permission.Decision, string, error) {
	l.mu.Lock()
	mode := l.mode
	l.mu.Unlock()
	if p.Action == "shell" {
		switch {
		case p.Host:
			return permission.Decision{Effect: "ask", Reason: "샌드박스 밖: 네트워크·쓰기 제한 없음"}, mode, nil
		case mode == "default":
			return permission.Decision{Effect: "ask"}, mode, nil
		default:
			return permission.Decision{Effect: "allow"}, mode, nil
		}
	}
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return permission.Decision{}, mode, err
	}
	return rules.Decide(l.c.Repo, mode, p.Action, p.Target), mode, nil
}
