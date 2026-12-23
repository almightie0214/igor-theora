package conversation

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/store"
)

// How long a person may allow what a card asks. A card that says neither can only be allowed once.
const (
	keepConversation = "conversation"
	keepAlways       = "always" // as a rule, or for the conversation
)

// Allowed is what the person let this conversation do. A saved rule still in force carries its place in the rule list.
type Allowed struct {
	store.Allowance
	Rule *permission.Rule `json:"rule,omitempty"`
	N    int              `json:"n,omitempty"`
}

func (e *Engine) Allowed(id string) ([]Allowed, error) {
	rows, err := e.Store.Allowances(id)
	if err != nil {
		return nil, err
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	r, err := e.loadRules()
	if err != nil {
		return nil, err
	}
	rules := r.List()
	list := []Allowed{}
	for _, row := range rows {
		a := Allowed{Allowance: row}
		if len(row.Rule) > 0 {
			if err := json.Unmarshal(row.Rule, &a.Rule); err != nil {
				return nil, err
			}
		}
		if a.Decision == "rule" {
			a.N = slices.IndexFunc(rules, func(rule permission.Rule) bool { return rule.Same(*a.Rule) })
			if a.N < 0 || slices.ContainsFunc(list, func(other Allowed) bool { return other.Decision == "rule" && other.N == a.N }) {
				continue
			}
			a.Rule = &rules[a.N]
		}
		if a.Rule != nil {
			a.Target = a.Rule.Target
		}
		list = append(list, a)
	}
	return list, nil
}

// TakeBack ends what the person allowed for the rest of a conversation. ask is the question they answered so.
func (e *Engine) TakeBack(id, ask string) error {
	list, err := e.Allowed(id)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(a Allowed) bool { return a.ID == ask && a.Decision == keepConversation })
	if i < 0 {
		return lang.Errorf("이 대화 동안 허용한 것이 아님")
	}
	if err := e.Store.ConversationEvent(id, "answer", "permission", list[i].Name, map[string]string{"id": ask, "decision": "taken_back"}); err != nil {
		return err
	}
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil || list[i].Action != "web" {
		return nil
	}
	// An answer to a card reads the rules under l.mu, so neither lock is held while the other is taken here.
	e.settings.Lock()
	rules, err := e.loadRules()
	e.settings.Unlock()
	if err != nil {
		return err
	}
	l.mu.Lock()
	x := l.exec
	l.mu.Unlock()
	if x != nil {
		x.network.Forget(func(host string) bool { return rules.Matches(*list[i].Rule, l.c.Repo, "web", host) })
	}
	return nil
}

// keeping says how long the person may allow what the card asks.
func (p *Pending) keeping() string {
	switch {
	case p.fixed:
		return ""
	case p.Action == "shell", p.Action == "mcp", p.Action == "write", p.Rule != nil && !p.Rule.Default:
		// Neither is saved as a rule, and a saved one would not win over the person's own rule to ask.
		return keepConversation
	}
	return keepAlways
}

// allowLonger checks an answer that covers more than this call, and saves the rule it makes.
func (l *live) allowLonger(p *Pending, a *Answer) error {
	needed := lang.Errorf("이번 호출을 허용할 수 있는 규칙이 필요함")
	if p.Keep == "" || a.Decision == "rule" && p.Keep != keepAlways {
		return needed
	}
	if p.Action == "shell" || p.Action == "mcp" { // The same command, or the same tool.
		a.Rule = nil
		return nil
	}
	if a.Rule == nil || a.Rule.Effect != "allow" {
		return needed
	}
	covers := func(r *permission.Rules) error {
		if !r.Matches(*a.Rule, l.c.Repo, p.Action, p.Target) {
			return lang.Errorf("이번 호출에 맞지 않는 규칙")
		}
		return nil
	}
	if a.Decision == keepConversation {
		a.Rule.Project = ""
		l.settings.Lock()
		defer l.settings.Unlock()
		rules, err := l.loadRules()
		if err != nil {
			return err
		}
		return covers(rules)
	}
	return l.changeRule(func(r *permission.Rules) error {
		if err := covers(r); err != nil {
			return err
		}
		if err := r.Add(*a.Rule); err != nil {
			return err
		}
		// The record keeps the rule as it was saved.
		rules := r.List()
		*a.Rule = rules[len(rules)-1]
		return nil
	})
}

// kept finds what the person allowed for the rest of the conversation that covers this request.
func (l *live) kept(p Pending) (*store.Allowance, error) {
	rows, err := l.Store.Allowances(l.c.ID)
	if err != nil {
		return nil, err
	}
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		if a.Decision != keepConversation || a.Action != p.Action {
			continue
		}
		var covers bool
		switch p.Action {
		case "shell":
			covers = a.Request == p.Request
		case "mcp":
			covers = a.Target == p.Target
		default:
			var rule permission.Rule
			if err := json.Unmarshal(a.Rule, &rule); err != nil {
				return nil, err
			}
			covers = rules.Matches(rule, l.c.Repo, p.Action, p.Target)
		}
		if covers {
			return &a, nil
		}
	}
	return nil, nil
}

// fingerprint names a request by all that makes it do what it does, so that the same one is known when it comes again.
func fingerprint(parts ...any) string {
	data, _ := json.Marshal(parts) // text, maps of text and JSON always encode
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p Pending) shellRequest(plan shellPlan, scope writeScope) string {
	env := p.Env
	if len(env) == 0 {
		env = nil
	}
	return fingerprint("shell", p.Target, p.Stdin, env, plan.dir, plan.mode == "full",
		slices.Sorted(slices.Values(scope.Write)), slices.Sorted(slices.Values(scope.Create)))
}

// sameArguments puts a call's arguments in one form, whatever order their names came in.
func sameArguments(args json.RawMessage) any {
	var value any
	d := json.NewDecoder(bytes.NewReader(args))
	d.UseNumber()
	if d.Decode(&value) != nil {
		return string(args)
	}
	return value
}

// review asks the judge about a request, unless the person let the same one pass after the judge blocked it.
// A step the judge blocks keeps the request, so the person can.
func (l *live) review(request string, ask func() judge.Ruling) judge.Ruling {
	l.mu.Lock()
	heard := l.noticeThrough
	l.mu.Unlock()
	if free, err := l.Store.UseLeave(l.c.ID, request, heard); err != nil {
		return judge.Ruling{Effect: "deny", Reason: lang.Textf("판정 실패: 한 번 허용한 것을 읽을 수 없음 · %w", err)}
	} else if free {
		return judge.Ruling{Effect: "allow"}
	}
	r := ask()
	l.step.ruled(r)
	if r.Effect == "deny" {
		l.step.Request = request
	}
	return r
}

// endLeave ends the leave nobody used: what the assistant has heard of, which was for the turn that ends, or all of it.
// Callers hold l.mu.
func (l *live) endLeave(all bool) error {
	through := l.noticeThrough
	if all {
		through = math.MaxInt64
	}
	return l.Store.EndLeave(l.c.ID, through)
}

// AllowStep lets one call the judge blocked pass once. The assistant hears of it, in a turn of its own when none runs,
// and may make the same call again.
func (e *Engine) AllowStep(id string, event int64) error {
	_, step, err := e.step(id, event)
	if err != nil {
		return err
	}
	if step.Request == "" {
		return lang.Errorf("판정이 막은 호출이 아님")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	action := map[string]string{"shell": "shell", "mcp": "mcp"}[step.Kind]
	if action == "" {
		action = "write"
	}
	p := Pending{Kind: "permission", ID: rand.Text(), Action: action, Tool: step.Name, Target: step.Target}
	p.Name = p.title(e.language())
	answer := map[string]any{"id": p.ID, "decision": "allow_once", "request": step.Request,
		"text": fmt.Sprintf("판정이 막은 호출을 사람이 한 번 허용함: %s %s\n똑같은 호출을 한 번 더 하면 판정 없이 실행된다. 그 호출을 다시 하고 하던 일을 이어서 한다.", p.title(lang.Korean), step.Target)}
	if err := e.Store.LetThrough(id, event, p.Name, p, answer); err != nil {
		return err
	}
	e.wakeLocked(c)
	return nil
}
