package conversation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"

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
	if list[i].Action == "web" || list[i].Action == browserTool {
		defer e.Browser.Withdraw(id, list[i].Target) // when nothing remembers what it allowed any more
	}
	if list[i].Action == computerTool {
		e.Desk.Withdraw(id, list[i].Target)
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
		x.network.Forget(func(host string) bool { return rules.Matches(*list[i].Rule, placeOf(l.c), "web", host) })
	}
	return nil
}

// keeping says how long the person may allow what the card asks.
func (p *Pending) keeping() string {
	switch {
	case p.fixed, p.once, p.Judge != nil && p.Judge.Effect == "ask" && len(p.Judge.Risks) > 0:
		return ""
	case p.Request != "", p.Action == "mcp", p.Action == browserTool, p.Action == computerTool, p.Action == "write", p.Rule != nil && !p.Rule.Default:
		// None is saved as a rule, and a saved one would not win over the person's own rule to ask.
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
	if p.Request != "" || p.Action == "mcp" || p.Action == browserTool || p.Action == computerTool { // The same command or push, the same tool, or the same place or program.
		a.Rule = nil
		return nil
	}
	if a.Rule == nil || a.Rule.Effect != "allow" {
		return needed
	}
	covers := func(r *permission.Rules) error {
		if !r.Matches(*a.Rule, placeOf(l.c), p.Action, p.Target) {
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
func (e *Engine) kept(c store.Conversation, p Pending) (*store.Allowance, error) {
	if p.keeping() == "" {
		return nil, nil
	}
	rows, err := e.Store.Allowances(c.ID)
	if err != nil {
		return nil, err
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	rules, err := e.loadRules()
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		if a.Decision != keepConversation || a.Action != p.Action {
			continue
		}
		var covers bool
		switch {
		case p.Request != "", a.Request != "":
			covers = a.Request == p.Request
		case p.Action == "mcp", p.Action == browserTool, p.Action == computerTool:
			covers = a.Target == p.Target
		default:
			var rule permission.Rule
			if err := json.Unmarshal(a.Rule, &rule); err != nil {
				return nil, err
			}
			covers = rules.Matches(rule, placeOf(c), p.Action, p.Target)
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
	args := map[string]any{}
	for key, value := range p.shellArguments() {
		args[key] = sameArguments(value)
	}
	return fingerprint("shell", args, p.agent.ID, plan.dir, plan.free(),
		slices.Sorted(slices.Values(scope.Write)), slices.Sorted(slices.Values(scope.Create)))
}

// shellArguments is all a shell call was given but its folder, which is known by the place it names. To Theora's shell an
// argument with nothing in it is the same as none, and writes only says whether to ask. What either says to an agent's own
// shell is not known.
func (p Pending) shellArguments() map[string]json.RawMessage {
	var args map[string]json.RawMessage
	_ = json.Unmarshal([]byte(p.arguments), &args)
	delete(args, "dir")
	if p.agent.ID == "" {
		delete(args, "writes")
		maps.DeleteFunc(args, func(_ string, value json.RawMessage) bool {
			return slices.Contains([]string{`""`, "0", "false", "null", "{}"}, string(value))
		})
	}
	return args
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
