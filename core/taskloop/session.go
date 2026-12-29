package taskloop

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) event(piece, role, kind, summary, path string) error {
	return r.opts.Store.Event(r.task.ID, r.round, piece, role, kind, strings.Join(strings.Fields(summary), " "), path, nil)
}
func (r *run) gateSession(ctx context.Context, s session.Session) (session.Result, error) {
	s.ReviewTurn = fmt.Sprintf("final/%d/%s", r.round, s.ReviewTurn)
	s.ReviewPrompt = r.sharedEvidence("") + "\n" + s.ReviewPrompt
	return r.reviewSession(ctx, "", s)
}

// Parallel pieces may request a review at the same time. Hold the lock from
// checkpoint lookup through the last transcript write, never while implementing.
func (r *run) reviewSession(ctx context.Context, piece string, s session.Session) (session.Result, error) {
	r.reviewMu.Lock()
	defer r.reviewMu.Unlock()
	if err := ctx.Err(); err != nil {
		return session.Result{}, err
	}
	if piece == "" {
		// Final review can only use the independently checked candidate.
		if err := r.closeReviewer(); err != nil {
			return session.Result{}, err
		}
	}
	s.Role, s.Provider, s.Contract = "reviewer", r.opts.roles.Reviewer, strings.ReplaceAll(strings.TrimSuffix(reviewerContract.Text(), "\n"), "{{changeRestrictions}}", changeRestrictions())
	s.AgentsMD, s.ClaudeMD = r.agents, r.claude
	s.Tools.Review = true
	checkpoint, err := r.checkpoint("", s.Role)
	if err != nil {
		return session.Result{}, err
	}
	// Use the original rendering of the registered specification for a stable review ID.
	// A translation or a different heading on the same human words is not a new specification.
	s.ReviewTurn = fmt.Sprintf("%x/%s", sha256.Sum256([]byte(r.task.briefIn(lang.Korean))), s.ReviewTurn)
	inbox := make(chan []session.Message, 1)
	inbox <- []session.Message{{From: "harness", Text: s.ReviewPrompt}}
	s.Inbox = inbox
	return r.session(ctx, piece, s, nil, checkpoint)
}

func taskGuidance() string {
	return lang.Say("사고 토큰을 최소화 하고 필요한 만큼만 추론하라. 올바른 아이디어를 재평가 하거나 긴 이론적 논의를 생성하지 말라. 행동과 검증으로 끝없는 숙고를 대체하고 사고와 최종응답을 간결히 하라.")
}

func (r *run) session(ctx context.Context, piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint) (session.Result, error) {
	var err error
	if checkpoint.ID == 0 {
		owner := piece
		if s.Role == "reviewer" {
			owner = "" // Events and usage retain the reviewed piece.
		}
		checkpoint, err = r.opts.Store.StartSession(r.task.ID, owner, s.Role, r.dir)
	} else {
		s.Resume = true
		err = r.opts.Store.ReopenSession(checkpoint.ID)
	}
	s.Transcript = checkpoint.Path
	s.Worker = r.opts.WorkerExe
	if err != nil {
		r.abort(err)
		return session.Result{}, err
	}
	if at := sessionStage(s, piece); at.name != "" {
		defer r.enterStage(at, checkpoint.ID, "")()
	}
	s.Contract = strings.TrimSpace(s.Contract) + "\n\n" + taskGuidance()
	if runtime.GOOS == "windows" && (s.Role == "implementer" || s.Role == "reviewer") {
		s.Contract += "\n" + sandbox.WindowsShellAdvice()
	}
	s.Compact, s.Tools.Stall, s.Thoughts = r.opts.compact, r.opts.stall, r.opts.thoughts
	var delivery taskDelivery
	if s.Role == "orchestrator" {
		s.WorkDir = filepath.Dir(r.work)
		s.BeforeReceive = func() ([]session.Message, error) { return delivery.begin(ctx, r) }
	}
	s.Provider = usageProvider{Provider: s.Provider, run: r, piece: piece, role: s.Role, sessionID: checkpoint.ID}
	var recordErr error
	backgrounds := map[uint64]int{}
	s.Record = func(e session.Event) {
		if recordErr != nil {
			return
		}
		if e.Received {
			// The transcript holds the messages, whether a model call or a CLI tool result carries them.
			if recordErr = delivery.end(true); recordErr != nil {
				r.abort(recordErr)
			}
			return
		}
		recordErr = r.recordEvent(piece, s.Role, checkpoint.Path, report, e)
		if recordErr != nil {
			r.abort(recordErr)
			return
		}
		if e.Request != nil && !e.Memo && s.Role == "orchestrator" {
			recordErr = r.specReceived()
			if recordErr != nil {
				r.abort(recordErr)
				return
			}
		}
		if report != nil && e.Work != nil {
			recordErr = r.recordWork(piece, report, e.Work, backgrounds)
			if recordErr != nil {
				r.abort(recordErr)
			}
		}
	}
	if s.Role == "implementer" && piece != "" {
		s.AfterTool = func(call, _ codex.Item) error {
			id, err := r.store.Snapshot(ctx)
			if err != nil {
				return err
			}
			err = r.event(piece, s.Role, "snapshot", call.CallID+" "+id, s.Transcript)
			if err != nil {
				r.abort(err)
			}
			return err
		}
	}
	res, err := session.Run(ctx, s)
	err = errors.Join(err, delivery.end(false))
	if report != nil {
		report.Tokens += res.Usage.Input + res.Usage.Output
	}
	endErr := r.opts.Store.EndSession(checkpoint.ID, string(res.Reason))
	if endErr != nil {
		r.abort(endErr)
	}
	return res, errors.Join(err, recordErr, endErr)
}

func (r *run) specReceived() error {
	if r.previous == nil || r.previous.SpecNotice == "" {
		return nil
	}
	if err := r.opts.Store.SpecNotified(r.task.ID); err != nil {
		return err
	}
	r.previous.SpecNotice = ""
	return nil
}

func (p *pieceReport) command(w *session.WorkFact, backgrounds map[uint64]int) {
	f := commandFact{Command: w.Command, Verify: w.Verify, Dir: w.Dir, Exit: w.Exit, Stopped: w.Stopped, Error: w.Fault()}
	if w.Background != 0 {
		if i, ok := backgrounds[w.Background]; ok {
			p.Commands[i] = f
			return
		}
		backgrounds[w.Background] = len(p.Commands)
	}
	p.Commands = append(p.Commands, f)
}

// taskDelivery hands the orchestrator the messages sent to its Task. They count as delivered once
// the transcript holds them; a session that ends first returns them for the next one.
type taskDelivery struct{ finish func(bool) error }

func (d *taskDelivery) begin(ctx context.Context, r *run) ([]session.Message, error) {
	rows, finish, err := r.opts.Store.BeginDelivery(ctx, r.task.ID)
	d.finish = finish
	var inbox []session.Message
	for _, row := range rows {
		inbox = append(inbox, session.Message{From: "human", Instruction: true, Text: row.Body})
	}
	return inbox, err
}

func (d *taskDelivery) end(recorded bool) error {
	if d.finish == nil {
		return nil
	}
	finish := d.finish
	d.finish = nil
	return finish(recorded)
}

func (r *run) recordEvent(piece, role, path string, report *pieceReport, e session.Event) error {
	if e.MCP != nil {
		return r.recordMCP(piece, role, path, *e.MCP)
	}
	if e.Response != nil {
		if role == "implementer" && report != nil && !e.Memo && e.Response.Usage.Input > 0 {
			report.LastInput = e.Response.Usage.Input
		}
		return r.recordResponse(piece, role, path, e)
	}
	kind, summary := eventSummary(e)
	if e.Memo {
		kind = "memo_" + kind
	}
	if e.Err != nil {
		summary += " " + e.Err.Error()
	}
	if err := r.event(piece, role, kind, summary, path); err != nil {
		return err
	}
	if e.Work != nil && e.Work.Command != "" {
		return r.stalled(strings.TrimSpace(piece+" "+role), e.Work.Command, e.Work.Stopped)
	}
	return nil
}

// Capture the round at the provider call, including retries made by a background memo.
type usageProvider struct {
	session.Provider
	run       *run
	piece     string
	role      string
	sessionID int64
}

func (p usageProvider) Exchange(ctx context.Context, req codex.Request, run provider.RunCLI) (codex.Response, error) {
	round, err := p.run.callRound(p.piece)
	if err != nil {
		p.run.abort(err)
		return codex.Response{}, err
	}
	return p.Provider.Exchange(p.metered(ctx, round), req, run)
}
func (p usageProvider) metered(ctx context.Context, round int) context.Context {
	return codex.WithMeter(ctx, errLimit, func(d codex.Destination) (func(*codex.Response) error, error) {
		return p.run.opts.budget.begin(invocation{Destination: d, Round: round, Piece: p.piece, Role: p.role, Session: p.sessionID})
	})
}

func (r *run) callRound(id string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id != "" {
		p := r.findLocked(id)
		if p.Rounds[len(p.Rounds)-1] != r.round {
			if err := r.opts.Store.JoinPieceRound(r.task.ID, id, r.round); err != nil {
				return 0, err
			}
			p.Rounds = append(p.Rounds, r.round)
		}
	}
	return r.round, nil
}

func eventSummary(e session.Event) (kind, summary string) {
	switch {
	case e.Request != nil:
		return "model_request", lang.Say("%d items, %d tools", len(e.Request.Items), len(e.Request.Tools))
	case e.Compaction != nil:
		return "compaction", lang.Say("%d input tokens, items %d-%d", e.Compaction.InputTokens, e.Compaction.First, e.Compaction.Last)
	case e.Refused != nil:
		return "attachment_refused", e.Refused.Line()
	case e.Window != nil:
		return "window_refresh", fmt.Sprintf("%s/%s %d -> %d", e.Window.Provider, e.Window.Model, e.Window.Old, e.Window.New)
	case e.Work != nil && e.Work.Command != "":
		summary := e.Work.Command
		if e.Work.Exit != nil {
			summary += " (" + sandbox.Outcome(*e.Work.Exit, e.Work.Stopped) + ")"
		}
		if fault := e.Work.Fault(); fault != "" {
			summary += " · " + fault
		}
		return e.Item.Kind, summary
	case e.Item.Kind == "function_call_output":
		if e.ToolFailed {
			return e.Item.Kind, lang.Say("%s %s rejected", e.Item.Name, e.Item.CallID)
		}
		return e.Item.Kind, lang.Say("%s %s (%d bytes)", e.Item.Name, e.Item.CallID, len(e.Item.Output))
	default:
		return e.Item.Kind, e.Item.Name + " " + e.Item.CallID
	}
}

// stalled records the worker stopping a command that made no progress, so the
// cause shows in the decisions and the progress output, not only in a log.
func (r *run) stalled(who, command, stopped string) error {
	if stopped != "stalled" {
		return nil
	}
	return r.decide("decision", "harness", lang.Say("%s 명령이 진전 없음", who), lang.Say("명령을 멈춤: %s", command),
		lang.Say("%s · %v %s 동안 출력과 입출력이 늘지 않음", who, sandbox.StopText(stopped), cmp.Or(r.opts.stall, sandbox.DefaultStall)))
}

func (r *run) recordWork(piece string, report *pieceReport, work *session.WorkFact, backgrounds map[uint64]int) error {
	if work.FirstLine > 0 {
		report.noteRange(work.Path, work.FirstLine, work.LastLine)
	}
	if work.Command == "" {
		return nil
	}
	report.command(work, backgrounds)
	return r.opts.Store.PieceCommands(r.task.ID, piece, report.Commands)
}
