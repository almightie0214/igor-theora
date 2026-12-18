package taskloop

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed contract.md
var implementerContract string

const acceptanceContract = `## 이번 조각은 인수 테스트만 작성한다
기존 사용 경로에서 각 auto 기준의 기능 부재가 드러나는 최소 사례를 작성한다. 가능하면 실제 요청에서 관찰한 결과 한 가지로 여러 내부 단계를 함께 확인한다. 같은 증상을 계층마다 다시 검사하지 않는다. 보존할 경계 동작은 기존 검사나 일회성 명령으로 base에서 확인하고 결과를 요약한다. 추가 호환성 테스트는 일반 조각에 맡긴다. 아직 없는 인터페이스를 직접 호출해야 하는 추가 검증은 ask로 조율자에게 구현 단계 담당을 정하게 한다. 기존 진입점에서 각 auto 기준의 기능 부재는 반드시 확인한다. 기능 구현은 일반 조각에 맡긴다. 요구가 바뀐 기존 테스트는 고치거나 지우되 무관한 검증은 보존한다. 바꾼 파일 전체가 고정된다.
command는 이 조각에서 추가·수정한 테스트를 모두 포함하고 무관한 기존 테스트는 제외한다. 이미 통과하는 호환성 사례도 이 조각에서 추가·수정했다면 같은 명령에 포함한다. 각 auto 기준마다 기능 부재로 실패하는 사례가 있어야 하며 호환성 사례의 통과는 허용한다. 테스트 미발견, 컴파일·환경·명령 오류는 근거가 될 수 없다.
의도한 실패를 확인하면 구현이나 전체 검사로 넘어가지 말고 report에 status=done, command에 해당 명령, summary에 기준별 기대와 관찰한 실패를 적는다. 하네스가 base에서 다시 확인한다.`

const implementationContract = `## 이번 조각은 기능을 구현한다
맡은 동작을 실제 사용 경로에서 구현한다. 고정한 인수 테스트가 있으면 파일과 명령을 보존하고 삭제된 경로도 되살리지 않는다. 고정 상태를 훼손했다면 원래대로 복원한다. 실패하면 실제 구현에서 원인을 찾는다.
인수 테스트에서 찾은 경로와 실행 결과부터 활용한다. 변경과 직접 관련된 검사부터 실행한다. 입력을 엄격하게 하거나 기본값·형식을 바꾸면 기존에 허용하던 경계값과 새로 거부할 비슷한 값을 짝지어 검사한다. 보존할 동작과 오류 종류까지 비교하고 추가 회귀 검증은 고정된 파일 밖에 둔다. 다른 조각이 맡은 미완성 동작은 구분해 보고한다. 맡은 기준과 영향받는 기존 동작을 확인했으면 탐색을 마치고 report에 status=done을 낸다. 전체 후보의 판정은 하네스와 리뷰어에게 맡긴다.`

type piece struct {
	ID          string       `json:"piece"`
	Rounds      []int        `json:"rounds"`
	Description string       `json:"description"`
	Acceptance  bool         `json:"acceptance"`
	Status      string       `json:"status"`
	Start       string       `json:"start_snapshot"`
	Question    string       `json:"question,omitempty"`
	Report      *pieceReport `json:"report,omitempty"`
	prior       pieceReport
	reply       chan string
}

func (p *piece) addRound(round int) {
	if p.Rounds[len(p.Rounds)-1] != round {
		p.Rounds = append(p.Rounds, round)
	}
}

type acceptanceSubmission struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
}

type pieceReport struct {
	Submitted  *acceptanceSubmission `json:"submitted,omitempty"`
	Pinned     *gate.Acceptance      `json:"pinned,omitempty"`
	Reviews    []pieceReview         `json:"reviews,omitempty"`
	Status     string                `json:"status"`
	Start      string                `json:"start_snapshot"`
	End        string                `json:"end_snapshot"`
	Changes    changeSummary         `json:"changes"`
	ReadRanges []sourceRange         `json:"read_ranges,omitempty"`
	Commands   []commandFact         `json:"commands"`
	Tokens     int                   `json:"tokens"`
	Summary    string                `json:"summary,omitempty"`
	Detail     string                `json:"detail,omitempty"`
}
type commandFact struct {
	Command string `json:"command"`
	Verify  bool   `json:"verify,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Exit    *int   `json:"exit_code"`
	Stopped string `json:"stopped,omitempty"`
	Error   string `json:"error,omitempty"` // why the worker could not fully report the command
}

func (r *run) findLocked(id string) *piece {
	i := slices.IndexFunc(r.pieces, func(p *piece) bool { return p.ID == id })
	if i < 0 {
		return nil
	}
	return r.pieces[i]
}
func (r *run) activeLocked() bool {
	return slices.ContainsFunc(r.pieces, func(p *piece) bool { return p.Report == nil })
}

func (r *run) mustPinAloneLocked(acceptance bool) bool {
	if acceptance {
		return r.activeLocked()
	}
	return r.task.needsAcceptance() && r.acceptance == nil || slices.ContainsFunc(r.pieces, func(p *piece) bool { return p.Acceptance && p.Report == nil })
}

const unpinnedPiece = "an acceptance piece must run alone to pin its tests"

// Only the first implementation may take the pinned author's conversation.
// The piece lock spans the choice and its durable assignment.
func (r *run) authorSession() (int64, error) {
	for _, p := range slices.Backward(r.pieces) {
		if !p.Acceptance {
			break
		}
		if p.Report != nil && p.Report.Pinned != nil {
			c, err := r.checkpoint(p.ID, "implementer")
			if err != nil || c.Reason != string(session.Reported) {
				return 0, err
			}
			return c.ID, nil
		}
	}
	return 0, nil
}

func (r *run) spawn(ctx context.Context, desc string, acceptance, fresh bool) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case acceptance && !r.task.needsAcceptance():
		return reject("no auto criterion; spawn a regular piece (일반 조각으로 띄우세요)")
	case acceptance && r.acceptance != nil:
		return reject("acceptance is already pinned. 고정한 테스트에 맞춰 구현할 일반 조각을 띄우세요.")
	case r.mustPinAloneLocked(acceptance):
		return reject(unpinnedPiece)
	}
	start, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	p := &piece{ID: fmt.Sprintf("p%d", len(r.pieces)+1), Rounds: []int{r.round}, Description: desc, Acceptance: acceptance, Status: "running", Start: start}
	var author int64
	if !acceptance && !fresh && r.acceptance != nil {
		author, err = r.authorSession()
		if err != nil {
			return output("", err)
		}
	}
	if err := r.opts.Store.StartPiece(r.task.ID, p.ID, desc, acceptance, start, author); err != nil {
		return output("", err)
	}
	r.pieces = append(r.pieces, p)
	if err := r.saveLocked(); err != nil {
		return output("", err)
	}
	r.workers.Go(func() { r.implement(p) })
	return output(p.ID, nil)
}

func (r *run) implement(p *piece) {
	report := p.prior
	report.Reviews = slices.Clone(report.Reviews)
	report.Start = p.Start
	report.Status, report.Summary, report.Detail = "", "", ""
	result, err := r.revisePiece(p, &report)
	if errors.Is(err, provider.ErrAllBlocked) {
		r.abort(err)
	}
	report.Status = string(result.Reason)
	if result.Report != nil {
		report.Status, report.Summary = result.Report.Status, result.Report.Summary
	}
	if err != nil {
		report.Status, report.Detail = "error", err.Error()
		if result.Reason == session.Canceled || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, provider.ErrAllBlocked) {
			report.Status = "canceled"
		}
	}
	// A canceled call may have written only part of a file.
	if err := r.finishPiece(context.WithoutCancel(r.ctx), p, &report); err != nil {
		r.abort(err)
	}
}

func (r *run) workPiece(p *piece, report *pieceReport, findings []session.Finding, notice session.Message) (res session.Result, err error) {
	assignment := implementationContract
	if p.Acceptance {
		assignment = acceptanceContract
	}
	contract := implementerContract + "\n" + assignment
	ask := harnessTool("ask", "Ask the orchestrator and wait for an answer.", []string{"question"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.ask(ctx, p, a.values["question"]) })
	brief := "# Piece " + p.ID + "\n" + p.Description + r.preparation + r.mcpWarnings
	if notice.Text != "" {
		notice.Text += r.sharedEvidence(p.ID)
	} else {
		brief += r.sharedEvidence(p.ID)
	}
	if a := r.acceptance; !p.Acceptance && a != nil {
		brief += "\n\n# 고정한 인수 테스트\n명령\n" + a.Command + "\n고정 경로\n" + jsonText(slices.Sorted(maps.Keys(a.FileHashes)))
	}
	s := session.Session{Role: "implementer", WorkDir: r.work, Provider: r.opts.roles.Implementer, Contract: contract, TaskBrief: r.task.brief(), AgentsMD: r.agents, ClaudeMD: r.claude, Brief: brief,
		Tools: session.Tools{Findings: findings, MCPProgress: r.mcpProgress, Acceptance: p.Acceptance, Harness: []session.HarnessTool{ask}}}
	checkpoint, err := r.pieceSession(p.ID, report, notice, &s)
	if err != nil {
		return res, err
	}
	if checkpoint.Reason == string(session.ContextFull) {
		s.Brief = brief + "\n\n# Handoff\n" + jsonText(report)
	}
	for {
		s.Tools.MCP = r.liveMCP()
		res, err = r.implementerSession(p.ID, s, report, checkpoint)
		checkpoint = store.Checkpoint{}
		s.Inbox = nil
		if err != nil || res.Reason != session.ContextFull {
			return res, err
		}
		end, err := r.store.Snapshot(r.ctx)
		if err != nil {
			return res, err
		}
		diff, err := r.store.Diff(r.ctx, p.Start, end, 0)
		if err != nil {
			return res, err
		}
		report.End, report.Changes = end, summarize(diff.Changes)
		s.Brief = brief + "\n\n# Handoff\n" + jsonText(report)
	}
}

func (r *run) finishPiece(ctx context.Context, p *piece, report *pieceReport) error {
	status := report.Status
	if status != "canceled" {
		report.Submitted = nil
	}
	// Acceptance must pin exactly the tree inspected by the reviewer.
	if !p.Acceptance || status != "done" {
		var err error
		if status == "canceled" {
			report.End, err = r.store.Tip(ctx)
		} else {
			report.End, err = r.store.Snapshot(ctx)
		}
		if err != nil {
			return err
		}
		diff, err := r.store.Diff(ctx, p.Start, report.End, 0)
		if err != nil {
			return err
		}
		report.Changes = summarize(diff.Changes)
		report.Pinned = nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var pin *store.Pin
	if a := report.Pinned; a != nil {
		d := r.newDecision("decision", "harness", "인수 테스트 조각 완료", "인수 테스트 고정 "+report.End, "base 실행 확인과 전체 리뷰를 통과한 명령과 파일을 고정함")
		pin = &store.Pin{Command: a.Command, Hashes: a.FileHashes, Decision: store.Decision(d)}
	}
	if err := r.opts.Store.FinishPiece(r.task.ID, p.ID, status, report.End, report, pin); err != nil {
		return err
	}
	if pin != nil {
		r.acceptance = report.Pinned
		d := gate.Decision(pin.Decision)
		r.decisions = append(r.decisions, d)
		r.notifyDecision(d)
	}
	p.Status, p.Report, p.Question = status, report, ""
	r.publishLocked(p.ID, jsonText(p))
	return r.saveLocked()
}

func (r *run) rollback(ctx context.Context, id string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeLocked() {
		return reject("cannot roll back with active pieces")
	}
	if err := r.store.Restore(ctx, id); err != nil {
		return reject(err.Error())
	}
	current, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	r.current = current
	return output(id+" 작업 영역의 .git(외부 git)과 어긋날 수 있습니다.", nil)
}
