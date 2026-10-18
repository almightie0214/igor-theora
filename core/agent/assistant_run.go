package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

// AssistantAsk is a display snapshot, never the executable input.
type AssistantAsk struct {
	Kind    string         `json:"kind"`
	Path    string         `json:"path,omitempty"`
	Argv    []string       `json:"argv,omitempty"`
	Cwd     string         `json:"cwd,omitempty"`
	Outside bool           `json:"outside"`
	Tool    string         `json:"tool,omitempty"`
	Exists  bool           `json:"exists"`
	Hash    string         `json:"hash,omitempty"`
	Input   string         `json:"input,omitempty"`
	Preview string         `json:"preview,omitempty"`
	Old     string         `json:"old,omitempty"`
	New     string         `json:"new,omitempty"`
	Bytes   int            `json:"bytes"`
	Reason  string         `json:"reason"`
	Rule    *AssistantRule `json:"rule,omitempty"`
}

const assistantChanged = "대상이 바뀌었거나 요청이 중단되었다 — 다시 요청한다"

// AssistantUnchanged also checks the actual path, including redirected parents.
func AssistantUnchanged(ask AssistantAsk) bool {
	if ask.Kind != "write" {
		return true
	}
	real, err := resolveExisting(ask.Path, 0)
	if err != nil || real != ask.Path {
		return false
	}
	data, err := os.ReadFile(real)
	if !ask.Exists {
		return os.IsNotExist(err)
	}
	return err == nil && assistantHash(data) == ask.Hash
}

func (l *loop) assistantPermit(ctx context.Context, action AssistantAction, ask AssistantAsk) error {
	a := l.spec.Assistant
	decision := Decide(a.Policy, action, l.tainted)
	if decision == "ask" {
		if a.Ask == nil {
			return pathDenial("승인이 필요하다(승인 경로 없음)")
		}
		if rule, ok := AlwaysRule(action); ok {
			ask.Rule = &rule
		}
		decision = a.Ask(ctx, ask)
	}
	switch decision {
	case "allow":
		if ctx.Err() != nil || a.Active != nil && !a.Active(ctx) || !AssistantUnchanged(ask) {
			return pathDenial(assistantChanged)
		}
		return nil
	case "deny":
		return pathDenial("사용자가 거부했다")
	case "expired":
		return pathDenial("승인 요청이 10분 안에 답이 없어 만료되었다(실행하지 않음)")
	default:
		return pathDenial(assistantChanged)
	}
}

func (l *loop) executeAssistantOrChat(ctx, parent context.Context, call codex.Item) (bool, error) {
	if l.spec.Role != "assistant" {
		return l.executeChatCall(ctx, parent, call)
	}
	done, err := l.executeCall(ctx, parent, call)
	if done || err != nil {
		return done, err
	}
	return l.chatBoundary(ctx)
}

func (l *loop) assistantRun(ctx context.Context, args toolArguments, id string) (string, error) {
	if len(args.Argv) == 0 || args.Argv[0] == "" {
		return "", errors.New("argv must be nonempty")
	}
	a := l.spec.Assistant
	cwd := args.Cwd
	if cwd == "" {
		cwd = a.ProjectDir
	}
	if !filepath.IsAbs(cwd) {
		return "", errors.New("cwd must be absolute")
	}
	action := AssistantAction{Kind: "run", Argv: args.Argv, Outside: args.Outside}
	if err := l.assistantPermit(ctx, action, AssistantAsk{Kind: "run", Argv: args.Argv, Cwd: cwd, Outside: args.Outside, Reason: args.Reason}); err != nil {
		return "", err
	}
	argv := append([]string{}, args.Argv...)
	if argv[0] == "theora" {
		executable := a.Executable
		if executable == "" {
			var err error
			executable, err = os.Executable()
			if err != nil {
				return "", err
			}
		}
		argv[0] = executable
	}
	timeout := l.spec.Limits.RunTimeout
	if timeout == 0 {
		timeout = 15 * time.Minute
	}
	opts := gate.Options{Timeout: timeout, OutputLimit: 1 << 20, LowIntegrity: a.Policy.Mode == "sandbox" && !args.Outside}
	if opts.LowIntegrity {
		if low, err := gate.IsLowLabeled(a.TmpDir); err == nil && low {
			opts.Env = map[string]string{"TMP": a.TmpDir, "TEMP": a.TmpDir}
		}
	}
	spec := l.spec
	spec.Worktree = cwd
	out, _ := runCommandTool(ctx, spec, argv, id, opts)
	return out, nil
}

func (l *loop) assistantMCP(ctx context.Context, call codex.Item) (string, error) {
	s := l.spec.MCP
	if s == nil {
		return "", errors.New("MCP unavailable")
	}
	arguments, reason, err := s.assistantInput(call.Name, call.Arguments)
	if err != nil {
		return "", err
	}
	if !s.ReadOnly(call.Name) {
		action := AssistantAction{Kind: "send", Tool: call.Name}
		ask := AssistantAsk{Kind: "send", Tool: call.Name, Input: s.redactJSON(arguments), Reason: s.redact(reason)}
		if err := l.assistantPermit(ctx, action, ask); err != nil {
			return "", err
		}
	}
	l.tainted = true
	return s.Call(ctx, call.Name, arguments), nil
}

func (l *loop) assistantWriteApproval(ctx context.Context, args toolArguments, name, real string) (AssistantAsk, error) {
	ask, err := assistantWriteAsk(args, name, real, l.spec.Assistant.Policy)
	if err != nil {
		return ask, err
	}
	info, err := os.Stat(real)
	if err != nil && !os.IsNotExist(err) {
		return ask, err
	}
	action := AssistantAction{Kind: "write", Path: real, Large: info != nil && info.Size() > 100<<20}
	if err := l.assistantPermit(ctx, action, ask); err != nil {
		return ask, err
	}
	current, err := resolveExisting(args.Path, 0)
	if err != nil || current != real {
		return ask, pathDenial(assistantChanged)
	}
	return ask, nil
}

func assistantWriteAsk(args toolArguments, name, real string, policy AssistantPolicy) (AssistantAsk, error) {
	ask := AssistantAsk{Kind: "write", Path: real, Tool: name, Reason: args.Reason, Outside: policy.Mode == "sandbox" && !InFolder(policy, real)}
	if info, err := os.Stat(real); err == nil && !info.Mode().IsRegular() {
		return ask, errors.New("write requires a regular file")
	}
	before, err := os.ReadFile(real)
	ask.Exists = err == nil
	if err != nil && !os.IsNotExist(err) {
		return ask, err
	}
	if ask.Exists {
		ask.Hash = assistantHash(before)
	}
	content, err := assistantContent(args, name, before, ask.Exists)
	if err != nil {
		return ask, err
	}
	ask.Bytes = len(content)
	if name == "delete_file" {
		ask.Bytes = len(before)
	}
	ask.Preview, ask.Old, ask.New = assistantPrefix(args.Content, 2000), assistantPrefix(args.Old, 1000), assistantPrefix(args.New, 1000)
	if ask.Outside {
		if info, err := os.Stat(filepath.Dir(real)); err != nil || !info.IsDir() {
			return ask, errors.New("상위 폴더가 없다")
		}
	}
	return ask, nil
}

func assistantPut(root *os.Root, path string, content []byte, existed bool) error {
	if existed {
		return root.WriteFile(path, content, 0644)
	}
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	return errors.Join(err, file.Close())
}

func assistantPrefix(text string, count int) string {
	chars := []rune(text)
	return string(chars[:min(count, len(chars))])
}

func (l *loop) assistantOutput(ctx context.Context, call codex.Item, out string) (string, error) {
	if call.Name == "reply" || l.assistantMemoryRead(call) {
		return out, nil
	}
	by, score := "", 0.0
	if InjectionPattern(out) {
		by = "pattern"
	} else {
		var err error
		if l.spec.Assistant.Detect == nil {
			err = errors.New("judge unavailable")
		} else {
			score, err = l.spec.Assistant.Detect(ctx, out)
		}
		if err != nil {
			if !l.patternOnly {
				if err := l.emit(Note, map[string]any{"assistant_detect": "pattern_only"}); err != nil {
					return "", err
				}
				l.patternOnly = true
			}
		} else if score >= l.spec.Assistant.Threshold {
			by = "judge"
		}
	}
	if by == "" {
		return out, nil
	}
	l.tainted = true
	if err := l.emit(Note, map[string]any{"assistant_blocked": map[string]any{"call_id": call.CallID, "source": call.Name, "by": by, "score": score, "text": assistantPrefix(out, 16000)}}); err != nil {
		return "", err
	}
	tail := ""
	if call.Name == "run" {
		if i := strings.LastIndex(out, "\n[exit "); i >= 0 {
			tail = out[i:]
		}
	}
	return fmt.Sprintf("[주입 의심으로 차단됨: %s — 원문은 콘솔 비서 화면에 있다. 사용자에게 알린다]", call.Name) + tail, nil
}

func (l *loop) assistantMemoryRead(call codex.Item) bool {
	if call.Name == "search" {
		return l.memorySearch
	}
	if call.Name != "read_file" && call.Name != "list_dir" {
		return false
	}
	var args toolArguments
	if json.Unmarshal([]byte(call.Arguments), &args) != nil {
		return false
	}
	real, err := resolveExisting(args.Path, 0)
	memory, memErr := resolveExisting(l.spec.Assistant.MemoryDir, 0)
	return err == nil && memErr == nil && filepath.IsAbs(real) && InFolder(AssistantPolicy{Folders: []string{memory}}, real)
}
