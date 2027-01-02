package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
)

// delegateTool hands work to the model that changes the files of a Task too.
const delegateTool = "delegate"

var (
	delegating = lang.Load("delegating.md") // for the model that hands work over
	delegated  = lang.Load("delegate.md")   // for the one that does it
)

// Delegate is the model that conversations hand work to. Without a provider they do all of it themselves.
type Delegate struct {
	Provider session.Provider
	Model    string // the one it tries first
}

// WorkFolder is where a conversation has the records of the work that it handed over. They go into its archive.
const WorkFolder = "delegated"

// workPath is where the record of the work of a number is.
func workPath(dir string, n int) string {
	return filepath.Join(dir, WorkFolder, strconv.Itoa(n)+".jsonl")
}

// hands tells whether the model of the conversation has another to hand work to. To hand it to the same one would only cost
// more, and the turn of a schedule only reads.
func (l *live) hands() bool {
	if l.alone() {
		return false
	}
	l.Engine.mu.Lock()
	defer l.Engine.mu.Unlock()
	return l.delegate.Provider != nil && l.model.Hands(l.delegate.Model)
}

func (l *live) delegateTool() session.HarnessTool {
	str := map[string]string{"type": "string"}
	t := showing(delegateTool, lang.Say("구현이나 수정처럼 큰 일을 작업 모델에 맡긴다. 작업 모델은 이 대화를 모르고 text만 읽으며, 같은 폴더에서 파일을 읽고 고치고 명령을 돌린다. 중간 점검(도구 8회, 연속 실패, 위험한 대량 삭제 보류)이나 사람의 말이 오면 다음 요청 앞에서 멈춰 서서 하네스가 직접 기록한 실행 내역을 돌려준다. 끝나서 보고할 때까지 기다리는 것이 아니며, 호출은 그 점검까지 돌아온다. title은 사람이 볼 한 줄 이름이다. 새로 맡길 때마다 이 대화에서 1부터 번호가 붙는다. 더 시키거나 고치게 하려면 continue에 그 번호를 주고 text에 할 말을 적는다. 멈춘 작업을 명시적으로 중단하려면 continue에 번호, stop=true와 text(어디까지인지 알려 줄 짧은 말)를 준다. 보류된 위험한 변경만 실행하게 하려면 continue와 approve_change=true를 준다."),
		map[string]any{"title": str, "text": str, "continue": map[string]any{"type": "integer", "minimum": 1}, "stop": map[string]any{"type": "boolean"}, "approve_change": map[string]any{"type": "boolean"}, "checkpoint": map[string]any{"type": "integer", "minimum": 1}}, []string{"title", "text"}, l.handOver)
	t.Description += "\n" + lang.Say("중간 점검: 작업 모델이 도구를 8번 실행하거나 실패가 이어지면 다음 요청 전에 멈춰 서서 하네스 기록을 돌려준다. checkpoint에 1 이상의 수를 주면 이번 작업의 점검 간격을 바꾼다. 위험한 대량 삭제는 권한 검사 뒤 실행 직전에 한 번 보류되며, 사용자가 승인한 같은 변경에만 approve_change=true로 실행을 허락할 수 있다. approve_change 없이 계속하면 보류는 풀리고 다시 점검한다. 실행 내역은 제어권이 돌아온 뒤에만 delegate_record로 자세히 본다.")
	t.Leaves = true
	return t
}

// handOver has the other model work until it reports, until it reaches a checkpoint, or until the person has words to be heard now.
func (l *live) handOver(ctx context.Context, raw json.RawMessage) (session.ToolResult, error) {
	if !l.hands() {
		return session.ToolResult{}, lang.Errorf("이 대화는 직접 작업으로 설정되어 작업 모델에 맡길 수 없음")
	}
	var a struct {
		Text          string
		Continue      int
		Stop          bool
		ApproveChange bool `json:"approve_change"`
		Checkpoint    int
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return session.ToolResult{}, err
	}
	if strings.TrimSpace(a.Text) == "" {
		return session.ToolResult{}, lang.Errorf("맡길 말이 비어 있음. 중단할 때도 text로 어디까지인지 알린다")
	}
	// Each model names its calls for itself, so those of the two are kept apart.
	step, steps := l.step, l.steps
	l.steps = map[string]*Step{}
	defer func() { l.step, l.steps = step, steps }()
	if a.Stop {
		return l.stopWork(a.Continue, a.Text)
	}
	h, err := l.handover(ctx, a.Continue)
	if err != nil {
		return session.ToolResult{}, err
	}
	step.Work, step.Served = h.n, []string{"implementer"}
	if a.Checkpoint > 0 {
		h.limit = a.Checkpoint
	}
	h.begin(codex.Item{Kind: "function_call", Name: delegateTool, Arguments: string(raw)})
	h.tell(ctx, a.Text, a.ApproveChange)
	step.Model = h.did.model
	return l.handedBack(h), nil
}

// stopWork ends a paused work session at the conversation model's explicit request.
func (l *live) stopWork(n int, text string) (session.ToolResult, error) {
	if n <= 0 {
		return session.ToolResult{}, lang.Errorf("멈춰 있는 작업 번호가 필요함")
	}
	h := l.handovers[n]
	if h == nil || !h.at.atGate {
		return session.ToolResult{}, lang.Errorf("이 대화에 멈춰 있는 작업 %d이 없음", n)
	}
	l.step.Work, l.step.Model = h.n, h.did.model
	summary := h.did.text()
	delete(l.handovers, h.n)
	h.stop()
	return session.ToolResult{Text: lang.Say("작업 %d을 중단했다. 한 데까지의 변경은 그대로 있다. 중단 사유: %s", h.n, text) + "\n" + summary}, nil
}

// handover finds work by its number. What has no session any more goes on from its record. Without a number it is new.
func (l *live) handover(ctx context.Context, n int) (*handover, error) {
	if h := l.handovers[n]; h != nil {
		return h, nil
	}
	resume := n != 0
	if resume {
		if _, err := os.Stat(workPath(l.c.Dir, n)); errors.Is(err, os.ErrNotExist) {
			return nil, lang.Errorf("이 대화에 작업 %d의 기록이 없음. continue 없이 새로 맡긴다", n)
		} else if err != nil {
			return nil, err
		}
	} else {
		var err error
		if n, err = l.nextWork(); err != nil {
			return nil, err
		}
	}
	h := &handover{l: l, n: n, inbox: make(chan []session.Message), gate: make(chan []session.Message), interrupt: make(chan struct{}, 1), hurry: make(chan struct{}, 1), rests: make(chan rest, 1)}
	s, err := l.handoverSession(ctx, h, resume)
	if err != nil {
		return nil, err
	}
	if err := h.open(ctx, s); err != nil {
		return nil, err
	}
	if l.handovers == nil {
		l.handovers = map[int]*handover{}
	}
	l.handovers[n] = h
	return h, nil
}

// nextWork is the first number that no work has, also none that the person went back over, or that the conversation knows of
// from the one it forked off.
func (l *live) nextWork() (int, error) {
	n, err := l.Store.LastWork(l.c.ID)
	for err == nil {
		n++
		_, err = os.Stat(workPath(l.c.Dir, n))
	}
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return n, err
}

// handoverSession is what the other model works in: the folder, the permissions and the commands of the conversation, and
// nothing of what was said there.
func (l *live) handoverSession(ctx context.Context, h *handover, resume bool) (session.Session, error) {
	l.mu.Lock()
	x := l.exec
	l.mu.Unlock()
	settings, _ := config.ReadSettings(l.Home, sandbox.DefaultStall) // the settings screen tells of a file that cannot be read
	s := session.Session{Role: "assistant", Unattended: true, WorkDir: l.c.Folder, Worker: l.Worker, Profile: l.Profile, Transcript: workPath(l.c.Dir, h.n), Resume: resume, Compact: settings.Compact,
		Permit: h.permit, Inbox: h.inbox, Interrupt: h.interrupt, Hurry: h.hurry, WordsWait: h.waits.Load, Record: h.record, BeginAssistantTurn: l.beginHandover,
		AssistantPrompt: func() (string, []session.HarnessTool) { return delegated.Text() + "\n" + l.placeAdvice(), nil },
		Tools:           session.Tools{Stall: settings.Stall, OpenExecutor: func() (session.Executor, error) { return x, nil }}}
	if err := l.beginHandover(&s); err != nil || resume {
		return s, err
	}
	_, branch, err := l.resolveProject(ctx, l.c.Folder)
	if err != nil {
		return s, err
	}
	where, err := l.projectInput(branch, &s, new(firstInput))
	if err != nil {
		return s, err
	}
	s.Brief = where + worktreeInput(l.c)
	return s, os.MkdirAll(filepath.Dir(s.Transcript), 0700)
}

// beginHandover takes the model that the person has chosen by now.
func (l *live) beginHandover(s *session.Session) error {
	e := l.Engine
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.providerErr != nil {
		return e.providerErr
	}
	if e.delegate.Provider == nil {
		return lang.Errorf("작업 모델이 정해져 있지 않음")
	}
	s.Provider = handedModel{e.delegate.Provider, l}
	return nil
}

// handedModel is asked under what the person holds the conversation to, as its own model is.
type handedModel struct {
	session.Provider
	l *live
}

func (m handedModel) Exchange(ctx context.Context, req codex.Request, run provider.RunCLI) (codex.Response, error) {
	req.ReadOnly = m.l.reads() != nil
	return m.Provider.Exchange(ctx, req, m.l.answering(run))
}

// handedBack is what the tool gives: what Theora saw the other model do, and what that model says of it.
func (l *live) handedBack(h *handover) session.ToolResult {
	switch {
	case h.at.over:
		delete(l.handovers, h.n)
		line, _ := why(cmp.Or(h.at.err, context.Canceled))
		return session.ToolResult{Failed: true, Text: "error: " + lang.Say("작업 %d이 끝나지 못하고 멈춤: %s\n한 데까지의 변경은 그대로 있다. continue=%d로 이어서 시키거나 직접 마무리한다.", h.n, line, h.n) + "\n" + h.did.text()}
	case h.at.atGate && h.at.checkpoint && !h.waits.Load():
		parts := []string{lang.Say("작업 %d이 중간 점검을 위해 다음 요청 앞에서 멈춰 섰다. 아래 실행 내역은 하네스가 직접 기록한 것이고 작업 모델의 말과 별개다.", h.n), h.did.text()}
		if risk := h.pendingRisk(); risk != "" {
			parts = append(parts, lang.Say("검토를 기다리는 위험한 변경: %s\n실행 전에 보류했고 아직 바뀌지 않았다.", risk))
		}
		if said := strings.Join(h.did.said, "\n\n"); said != "" {
			parts = append(parts, lang.Say("작업 모델이 쓴 말(보고가 아님):\n%s", said))
		}
		parts = append(parts, lang.Say("이대로 멈춰 있다. 계속하거나 지시를 고치려면 delegate에 continue=%d와 text를 주고, 이 작업을 그만두려면 continue=%d와 stop=true와 text를 준다. 상세 기록은 delegate_record로 본다.", h.n, h.n))
		return session.ToolResult{Text: strings.Join(parts, "\n\n")}
	case h.at.atGate:
		text := lang.Say("사람이 말을 보내 작업 %d을 멈춰 두었다. 한 데까지의 변경은 그대로 있고, 돌던 명령은 뒤에서 계속 돈다. 바로 뒤의 말에 답하고, 계속할 일이면 같은 응답에서 delegate에 continue=%d를 주어 이어서 시킨다. 부르기 전에는 멈춰 있다.", h.n, h.n) + "\n" + h.did.text()
		if risk := h.pendingRisk(); risk != "" {
			text += "\n" + lang.Say("검토를 기다리는 위험한 변경: %s\n실행 전에 보류했고 아직 바뀌지 않았다.", risk)
		}
		return session.ToolResult{Text: text}
	}
	said := cmp.Or(strings.Join(h.did.said, "\n\n"), lang.Say("(보고 없이 끝남)"))
	return session.ToolResult{Text: lang.Say("작업 %d이 끝남.", h.n) + "\n" + h.did.text() + "\n\n" + lang.Say("작업 모델의 보고:") + "\n" + said}
}

// heldWork tells of work that stays where words of the person had it stop: nobody would have it go on after the reply.
func (l *live) heldWork() string {
	if !l.hands() {
		return ""
	}
	for _, n := range slices.Sorted(maps.Keys(l.handovers)) {
		h := l.handovers[n]
		if !h.at.atGate {
			continue
		}
		if h.at.checkpoint {
			return lang.Say("작업 %d이 중간 점검에서 멈춰 있는데 응답이 끝나려 한다. 계속하거나 지시를 고치려면 delegate에 continue=%d와 text를 주고, 그만두려면 continue=%d와 stop=true와 text를 준다. 그대로 두고 사람에게 어디까지 됐는지 알리려면 그 사실을 적는다. 앞에서 한 답을 되풀이하지 않는다.", n, n, n)
		}
		return lang.Say("작업 %d이 끝나지 않은 채 멈춰 있는데 응답이 끝나려 한다. 계속할 일이면 delegate에 continue=%d를 주어 이어서 시킨다. 사람이 그만두라고 했으면 그대로 두고 어디까지 됐는지 알린다. 앞에서 한 답을 되풀이하지 않는다.", n, n)
	}
	return ""
}

// unfinished holds a reply open once when it would end with work or items of the to-do list left undone.
func (l *live) unfinished() (string, error) {
	todos, err := l.unfinishedTodos()
	return strings.TrimSpace(l.heldWork() + "\n" + todos), err
}
