package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

type Pending struct {
	ID           string            `json:"id"`
	Action       string            `json:"action"`
	Target       string            `json:"target"`
	Rule         *permission.Rule  `json:"rule"`
	Tool         string            `json:"tool"`
	Summary      string            `json:"summary"`
	Reason       string            `json:"reason,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Dir          string            `json:"dir,omitempty"`
	Spec         *taskloop.Task    `json:"spec,omitempty"`
	Words        []int             `json:"human_words,omitempty"`
	ContractName string            `json:"contract_name,omitempty"`
	ContractText string            `json:"contract_text,omitempty"`
	contractBlob string
}
type Answer struct {
	Decision string           `json:"decision"`
	Reason   string           `json:"reason,omitempty"`
	Rule     *permission.Rule `json:"rule,omitempty"`
}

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
	case "shell_output", "shell_stop", "recall":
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
		out, err := l.authorize(ctx, p)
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
	return l.authorize(ctx, p)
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
	p.Rule, p.Reason = d.Rule, d.Reason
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

func (l *live) ask(ctx context.Context, p *Pending) (string, error) {
	ans := make(chan string, 1)
	l.mu.Lock()
	l.pending, l.answer = p, ans
	err := l.Store.ConversationEvent(l.c.ID, "ask", "permission", p.Tool+" 권한 묻기", p)
	if err == nil {
		l.status("permission", "권한 답 기다림")
	}
	l.mu.Unlock()
	defer func() { l.mu.Lock(); l.pending = nil; l.answer = nil; l.mu.Unlock() }()
	if err != nil {
		return "", err
	}
	select {
	case reply := <-ans:
		return reply, nil
	case <-ctx.Done():
		l.mu.Lock()
		// A committed answer wins a simultaneous cancellation.
		if l.pending != nil {
			err = l.Store.ConversationEvent(l.c.ID, "answer", "permission", "권한 묻기 취소", map[string]string{"id": p.ID, "decision": "canceled"})
		}
		l.pending = nil
		l.mu.Unlock()
		return "", errors.Join(ctx.Err(), err)
	}
}
func (e *Engine) Reply(id, pid string, a Answer) error {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return errors.New("대기 중인 권한 요청이 없음")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.pending
	if p == nil || p.ID != pid {
		return errors.New("대기 중인 권한 요청이 아님")
	}
	var output string
	switch a.Decision {
	case "allow_once":
	case "deny":
		output = "error: 사람이 거부함"
		if a.Reason != "" {
			output += ": " + a.Reason
		}
	case "rule":
		if a.Rule == nil || a.Rule.Effect != "allow" || p.Reason != "" || p.Rule != nil && p.Rule.Locked {
			return errors.New("이번 호출을 허용할 수 있는 규칙이 필요함")
		}
		if err := e.changeRule(func(r *permission.Rules) error {
			if !r.Matches(*a.Rule, l.c.Repo, p.Action, p.Target) {
				return errors.New("이번 호출에 맞지 않는 규칙")
			}
			return r.Add(*a.Rule)
		}); err != nil {
			return err
		}
	default:
		return errors.New("알 수 없는 권한 답")
	}
	data := map[string]any{"id": pid, "decision": a.Decision, "reason": a.Reason, "rule": a.Rule}
	if err := l.Store.ConversationEvent(id, "answer", "permission", fmt.Sprintf("%s 권한 답 %s", p.Tool, a.Decision), data); err != nil {
		return err
	}
	l.status("working", "일하는 중")
	l.pending = nil
	l.answer <- output
	return nil
}
func (e *Engine) Interrupt(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.active[id]
	if l == nil {
		_, err := e.Store.Conversation(id)
		return err
	}
	select {
	case l.interrupt <- struct{}{}:
	default:
	}
	return nil
}
