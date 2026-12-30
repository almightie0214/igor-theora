package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// planMark goes with the person's words while the conversation plans. The contract says what it means.
func planMark() string { return lang.Say("[계획 모드]") }

type planArgs struct{ Title, Body string }

func (l *live) planTool() session.HarnessTool {
	str := map[string]string{"type": "string"}
	tool := harness("plan", lang.Say("계획을 문서로 내고 사람의 승인을 기다린다. title은 120자 이하 한 줄이다. body는 마크다운이고, 고쳐 낼 때도 계획 전체를 쓴다."),
		map[string]any{"title": str, "body": str}, []string{"title", "body"}, l.offerPlan)
	tool.Verbatim = true
	return tool
}

// offerPlan waits for the person as a question does. The words of the plan stay in the transcript, with the call.
func (l *live) offerPlan(ctx context.Context, raw json.RawMessage) (string, error) {
	var a planArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", err
	}
	a.Title = strings.TrimSpace(a.Title)
	if a.Title == "" || utf8.RuneCountInString(a.Title) > 120 || strings.ContainsFunc(a.Title, unicode.IsControl) {
		return "", lang.Errorf("계획의 title은 120자 이하의 한 줄 글이어야 함")
	}
	if strings.TrimSpace(a.Body) == "" {
		return "", lang.Errorf("계획의 body가 비어 있음")
	}
	return l.ask(ctx, &Pending{Kind: "plan", ID: rand.Text(), Tool: "plan", Name: a.Title, Summary: a.Title, Call: l.step.Call})
}

func readPlan(ctx context.Context, dir string, call int64) (a planArgs, err error) {
	item, err := session.ReadItemAt(ctx, filepath.Join(dir, "transcript.jsonl"), call)
	if err == nil {
		err = json.Unmarshal([]byte(item.Arguments), &a)
	}
	return a, err
}

// PlanView is a version of a plan, with all of them that there are.
type PlanView struct {
	Title    string              `json:"title"`
	Body     string              `json:"body"`
	Versions []store.OfferedPlan `json:"versions"`
}

// Plan reads the plan that an event of the conversation offered.
func (e *Engine) Plan(ctx context.Context, id string, event int64) (v PlanView, err error) {
	c, versions, i, err := e.planVersions(id, event)
	if err != nil {
		return v, err
	}
	a, err := readPlan(ctx, c.Dir, versions[i].Call)
	return PlanView{versions[i].Title, a.Body, versions}, err
}

// PlanChange compares a version of a plan with the one before.
func (e *Engine) PlanChange(ctx context.Context, id string, event int64) (change linediff.Change, err error) {
	c, versions, i, err := e.planVersions(id, event)
	if err != nil {
		return change, err
	}
	if i == 0 {
		return change, os.ErrNotExist
	}
	after, err := readPlan(ctx, c.Dir, versions[i].Call)
	if err != nil {
		return change, err
	}
	before, err := readPlan(ctx, c.Dir, versions[i-1].Call)
	if err != nil {
		return change, err
	}
	// A plan is no file: how its last line ends means nothing.
	return linediff.Diff(ctx, []byte(strings.TrimSpace(before.Body)+"\n"), []byte(strings.TrimSpace(after.Body)+"\n"), true)
}

func (e *Engine) planVersions(id string, event int64) (c store.Conversation, versions []store.OfferedPlan, i int, err error) {
	if c, err = e.Store.Conversation(id); err != nil {
		return c, nil, 0, err
	}
	all, err := e.Store.Plans(id)
	if err != nil {
		return c, nil, 0, err
	}
	at := slices.IndexFunc(all, func(p store.OfferedPlan) bool { return p.Event == event })
	if at < 0 {
		return c, nil, 0, os.ErrNotExist
	}
	i = all[at].Version - 1
	versions = all[at-i:]
	if next := slices.IndexFunc(versions[1:], func(p store.OfferedPlan) bool { return p.Version == 1 }); next >= 0 {
		versions = versions[:next+1]
	}
	return c, versions, i, nil
}

// planned says which version of a plan a row offered.
func (e *Engine) planned(id string, event int64) (int, error) {
	_, versions, i, err := e.planVersions(id, event)
	if err != nil {
		return 0, err
	}
	return versions[i].Version, nil
}

// StartPlanning has the conversation only read until the person lets a plan begin, or sets the mode.
func (e *Engine) StartPlanning(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if err := checkHeld(c.Model); err != nil {
		return err
	}
	l := e.active[id]
	if l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.loose != "" {
			return NotHeldError{lang.Errorf("지금 답하는 %s의 턴이 끝난 뒤에 켤 수 있습니다", l.loose)}
		}
	}
	if err := e.Store.StartPlanning(id); err != nil {
		return err
	}
	if l != nil {
		l.planning = true
	}
	return nil
}

// answerPlan lets the plan begin in a mode. What the person said of its parts follows as their next words.
func (l *live) answerPlan(p *Pending, a Answer) (after func(), err error) {
	if a.Decision == "deny" {
		return nil, l.finishAsk(a.Decision, map[string]any{"reason": a.Reason}, askResult{text: "error: " + lang.Say("사람이 거부함: %s", a.Reason)})
	}
	if a.Decision != "approve" || !permission.ValidMode(a.Mode) {
		return nil, lang.Errorf("계획을 승인하는 답과 권한 모드가 필요함")
	}
	output := lang.Say("사람이 계획을 승인함. 계획 모드가 아니며 이제 파일을 고칠 수 있다. 할 일 목록을 만들고 계획대로 한다.")
	var word store.HumanWord
	if len(a.Comments) > 0 {
		if word, err = prepareWord(a.Comments, "", "", nil); err != nil {
			return nil, err
		}
		output += lang.Say(" 바로 뒤의 사람 말에 계획에 단 댓글이 있다. 그대로 따른다.")
	}
	if after, err = l.setMode(a.Mode); err != nil {
		return nil, err
	}
	if len(a.Comments) > 0 {
		if _, err := l.Store.AddWord(l.c.ID, word); err != nil {
			return after, err
		}
	}
	return after, l.finishAsk(a.Decision, map[string]any{"mode": a.Mode}, askResult{text: output})
}

// StartElsewhere begins the plan that waits for an answer in a new conversation, which knows nothing but the plan. This
// one goes on planning. What the person said of parts of the plan goes along.
func (e *Engine) StartElsewhere(ctx context.Context, id, pid string, comments []Comment) (c store.Conversation, err error) {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	gone := lang.Errorf("기다리는 물음이 없음")
	if l == nil {
		return c, gone
	}
	l.mu.Lock()
	p, mode := l.pending, l.mode
	l.mu.Unlock()
	if p == nil || p.ID != pid || p.Kind != "plan" {
		return c, gone
	}
	plan, err := readPlan(ctx, l.c.Dir, p.Call)
	if err != nil {
		return c, err
	}
	was, err := e.Store.Conversation(id)
	if err != nil {
		return c, err
	}
	left, err := e.Store.LeftOut(id)
	if err != nil {
		return c, err
	}
	f, err := e.AttachFile(ctx, "", lang.Say("계획.md"), []byte(plan.Body))
	if err != nil {
		return c, err
	}
	files := []store.WordFile{f}
	c, err = e.Create(ctx, store.Beginning{Project: was.Project, Title: p.Name, Mode: mode, Model: was.Model, LeftOut: left}, comments, lang.Say("붙인 계획대로 구현해 줘"), files, When{})
	if err != nil {
		e.dropDraftFiles(e.newDrafts(), store.HumanWord{Files: files})
		return c, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending == p { // The person may have answered it on another screen meanwhile.
		err = l.finishAsk("elsewhere", map[string]any{"conversation": c.ID},
			askResult{text: lang.Say("사람이 이 계획을 새 대화에서 시작함. 구현은 그 대화가 한다. 이 대화는 계획 모드로 남는다.")})
	}
	return c, err
}

// setMode ends planning too. What it returns closes what full leave has no use for, once the lock is off. The caller holds
// the live session lock.
func (l *live) setMode(mode string) (after func(), err error) {
	if err := l.Store.SetConversationMode(l.c.ID, mode); err != nil {
		return nil, err
	}
	// The server can grant more tools while a plan is being discussed. An
	// approved plan continues in this very turn, without restarting the session.
	if l.planning {
		for name := range l.mcp.servers {
			l.mcp.refresh[name] = true
		}
	}
	l.mode, l.planning = mode, false
	if mode != "full" {
		return func() {}, nil
	}
	x := l.exec
	var boxes []*shellBox
	if x != nil {
		boxes = x.detachAllLocked()
	}
	return func() {
		if x != nil {
			x.closeBoxes(boxes)
		}
		l.fullLeave(l.c.ID)
	}, nil
}

// fullLeave takes back what the sandboxes of a conversation were let write to: it needs none now.
func (e *Engine) fullLeave(id string) {
	if cleanup := e.releaseRepos(id); cleanup != nil {
		e.recordSandboxNotice(id, lang.Errorf("저장소 쓰기 권한 회수 실패: %w", cleanup), e.access.cleanupTickets(cleanup)...)
	}
}
