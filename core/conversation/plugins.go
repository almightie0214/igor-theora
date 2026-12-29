package conversation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// pluginInput gives a new conversation the always-on parts of each plugin that is on: the text of its
// rules/*.md and what its SessionStart hooks print. Hooks never borrow a conversation's write grants.
// A rule or hook that fails is named in the input and shown to the person; the rest still apply.
func (l *live) pluginInput(ctx context.Context, x *executor, stall time.Duration, first *firstInput) {
	_, plugins, _ := config.LoadSkills(l.Home) // skillInput already reports a list that cannot be read
	var boxes []*shellBox
	defer func() { x.closeWorkers(boxes...) }()
	title := lang.Say("# 켠 플러그인의 규칙\n아래는 사람이 켠 플러그인이 이 대화에 넣은 지시다. 항상 따른다.\n")
	for _, p := range plugins {
		if !p.On {
			continue
		}
		var b strings.Builder
		pluginRules(&b, p, func(path string, err error) {
			l.pluginNotice(lang.Say("플러그인 %s 규칙 %s를 읽지 못함: %w", p.Name, filepath.Base(path), err))
		})
		boxes = append(boxes, l.runStartHooks(ctx, x, p, stall, &b)...)
		if b.Len() > 0 {
			first.add("plugin", p.Name, title+b.String())
			title = ""
		}
	}
}

func pluginRules(b *strings.Builder, p config.Plugin, failed func(path string, err error)) {
	for _, path := range p.Rules {
		text, err := ruleText(path)
		if err != nil {
			failed(path, err)
			continue
		}
		b.WriteString(lang.Say("## %s 규칙 %s\n%s\n", p.Name, filepath.Base(path), strings.TrimSpace(text)))
	}
}

// SkillText is what the skills and plugins that are on add to a new conversation, but for what the start hooks will print.
func SkillText(home string) string {
	_, plugins, _ := config.LoadSkills(home)
	var b strings.Builder
	b.WriteString(skillInput(home))
	for _, p := range plugins {
		if p.On {
			pluginRules(&b, p, func(string, error) {})
		}
	}
	return b.String()
}

func (l *live) runStartHooks(ctx context.Context, x *executor, p config.Plugin, stall time.Duration, b *strings.Builder) []*shellBox {
	if len(p.StartHooks) == 0 {
		return nil
	}
	// The proxy identifies a sandbox. Keep each plugin's proxy alive
	// through the last hook so late requests retain the plugin name.
	access := &hookAccess{x: x, plugin: p.Name}
	box, err := x.launch(ctx, shellPlan{}, writeScope{}, sandbox.Policy{Network: access.decide})
	if err != nil {
		return nil
	}
	for _, line := range p.StartHooks {
		access.mu.Lock()
		access.active = true
		access.mu.Unlock()
		out, err := l.startHook(ctx, box.worker, p, line, stall)
		access.finish()
		if err != nil {
			l.pluginNotice(lang.Say("플러그인 %s 시작 훅 실패 (%s): %w", p.Name, line, err))
			continue
		}
		if out != "" {
			b.WriteString(lang.Say("## %s 시작 훅\n%s\n", p.Name, out))
		}
	}
	return []*shellBox{box}
}

func ruleText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return readContractPreview(f)
}

// startHook runs a Claude Code SessionStart command in bash with the plugin's folder and the project in its
// environment and returns what it adds: hookSpecificOutput.additionalContext, or else its plain output.
func (l *live) startHook(ctx context.Context, worker *sandbox.Worker, p config.Plugin, line string, stall time.Duration) (string, error) {
	env := map[string]string{"CLAUDE_PLUGIN_ROOT": p.Dir, "CLAUDE_PROJECT_DIR": l.c.Folder}
	line, err := hookLine(line, env)
	if err != nil {
		return "", err
	}
	res, _, err := worker.Run(ctx, sandbox.Command{Line: line, Dir: l.c.Folder, Env: env, Stall: stall})
	if err != nil {
		return "", err
	}
	if res.Exit != 0 || res.Stopped != "" {
		detail := strings.TrimSpace(string(res.Stderr))
		if lines := strings.Split(detail, "\n"); len(lines) > 5 {
			detail = strings.Join(lines[len(lines)-5:], "\n")
		}
		return "", lang.Errorf("%s %s", sandbox.Outcome(res.Exit, res.Stopped), detail)
	}
	out := strings.TrimSpace(string(res.Stdout))
	var reply struct {
		Hook struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if strings.HasPrefix(out, "{") && json.Unmarshal([]byte(out), &reply) == nil {
		out = strings.TrimSpace(reply.Hook.Context)
	}
	if r := []rune(out); len(r) > 16<<10 {
		out = string(r[:16<<10]) + "\n… " + lang.Say("(앞부분만 표시)")
	}
	return out, nil
}

func (l *live) pluginNotice(line string) {
	if err := l.notice(l.c.ID, line, nil); err != nil {
		l.cancel(err)
	}
}

// Each callback keeps its plugin's identity through launcher shutdown.
type hookAccess struct {
	x      *executor
	plugin string
	mu     sync.Mutex
	active bool
	denied string
}

func (h *hookAccess) decide(ctx context.Context, host string, port int, commands []string) (bool, string) {
	allow, reason := h.x.hookNetwork(ctx, host, port, commands)
	if !allow {
		h.mu.Lock()
		late := !h.active || len(commands) == 0
		if !late {
			line := lang.Say("%s · %s", host, reason)
			if h.denied == "" {
				h.denied = line
			} else {
				h.denied = lang.Say("%s, %s", h.denied, line)
			}
		}
		h.mu.Unlock()
		if late {
			h.x.l.pluginNotice(lang.Say("플러그인 %s 시작 훅이 남긴 프로세스의 접속 거부: %s · %s", h.plugin, host, reason))
		}
	}
	return allow, reason
}

func (h *hookAccess) finish() {
	h.mu.Lock()
	h.active = false
	denied := h.denied
	h.denied = ""
	h.mu.Unlock()
	if denied != "" {
		h.x.l.pluginNotice(lang.Say("플러그인 %s 시작 훅 네트워크 거부: %s", h.plugin, denied))
	}
}
