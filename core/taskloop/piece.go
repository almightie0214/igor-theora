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

const acceptanceContract = `## 인수 테스트 작성 단계
각 auto 기준에 해당하는 실제 사용 경로와 그 동작을 다루는 기존 테스트부터 확인한다. 앞선 검증이 실패해 뒤의 동작까지 실행해 볼 수 없으면 비슷한 테스트에서 필요한 준비를 확인한다. 입력과 기대 결과, 실행 방법이 분명해지면 바로 최소 사례를 작성한다. 실패 원인이 모호하거나 필요한 맥락이 빠졌을 때 조사 범위를 넓힌다.
인수 테스트 고정 전에 ` + checkConflict + ` 기존 checks만 새 요구와 충돌한다면 근거를 summary에 남기고 독립된 인수 테스트를 작성한다. 인수 테스트 자체를 작성할 수 없을 때는 status=blocked로 보고한다. 기존 기대값 중 변경이 허용되고 새 요구와 충돌하는 부분만 갱신한다. 보존할 동작과 실패 조건은 그대로 검증한다. 함께 실행할 수 없는 허용된 갱신은 일반 조각에 위치와 이유를 전달한다.
기능 구현과 추가 회귀 검사는 일반 조각이 맡는다. 구현 뒤에만 가능한 검증은 조율자와 담당을 정한다.
완료 기준이 요구하는 값과 효과를 검증한다. 정상 결과도 거부할 수 있는 비교는 고정 전에 확인한다. 객체의 내부 상태나 호출 인자 전체는 그 자체가 명시된 계약일 때만 비교한다.
고정할 command는 이 조각에서 추가·수정한 테스트를 모두 실행하고 무관한 검사는 제외한다. 각 auto 기준마다 base에서 기능 부재로 실패하는 사례가 필요하다. 함께 실행한 호환성 사례는 통과해도 된다. 테스트 미발견이나 환경·컴파일·명령 오류는 기능 부재의 근거가 아니다.
기대했던 실패를 확인하면 report에 status=done, command에 실행 명령, summary에 기준별 기대와 관찰 결과를 적는다. 하네스가 base에서 다시 확인하며 변경 파일 전체가 고정된다.`

const implementationContract = `## 기능 구현 단계
앞서 확인한 사용 경로와 테스트를 바탕으로 맡은 동작을 구현한다. 고정한 명령과 파일은 삭제 상태까지 보존하고 훼손했다면 복원한다. 고정 검사가 실패하면 구현을 먼저 확인하고, 올바른 결과도 거부한다면 재현 근거와 함께 보고한다. 검사를 속이는 구현을 만들지 않는다.
검사 실패 시 ` + checkConflict + ` 변경이 허용된 고정 밖의 기대값 중 명시적으로 바뀐 요구와 충돌하는 부분만 갱신하고 관련 검사를 실행한다. 그 밖의 검증은 보존한다. 양립할 수 없으면 실패 항목별 근거와 나머지 검증 결과를 status=blocked로 보고한다. ` + conflictReview + `
변경한 동작이 요구를 충족하는지, 유지해야 할 동작이 기준 코드와 일치하는지 확인한다. 추가 검사는 고정 파일 밖에 둔다. 다른 조각의 미완성 작업은 구분해 보고하고 맡은 범위의 검증이 끝나면 report에 status=done을 낸다.`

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
	phase := "기능 구현"
	if p.Acceptance {
		phase = "인수 테스트 작성"
	}
	contract := implementerContract + "\n" + changeRestrictions + "\n\n" + acceptanceContract + "\n\n" + implementationContract
	ask := harnessTool("ask", "Ask the orchestrator and wait for an answer.", []string{"question"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.ask(ctx, p, a.values["question"]) })
	brief := "# Piece " + p.ID + "\n현재 단계: " + phase + "\n" + p.Description + r.preparation + r.mcpWarnings
	if p.Acceptance {
		brief += r.projectChecks()
	}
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
