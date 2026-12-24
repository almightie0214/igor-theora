package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	// ReviewFile keeps in the conversation folder what was made of the changes of its project.
	ReviewFile = "review.json"
	// reviewFolder holds what a review writes while it runs.
	reviewFolder = "review"
)

// Reviewed is what a person and a model made of the changes of a conversation.
type Reviewed struct {
	// Seen holds by its path the sum of the change of a file that the person has seen. Another change of it they have not.
	Seen   map[string]string `json:"seen,omitempty"`
	Review *Review           `json:"review,omitempty"` // the last one
}

// Review is what a model made of a comparison.
type Review struct {
	At       time.Time `json:"at"` // names it, too
	Range    string    `json:"range"`
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Summary  string    `json:"summary"`
	// Order names files in the order to read them in.
	Order    []string                `json:"order"`
	Files    map[string]ReviewedFile `json:"files"`
	Findings []Finding               `json:"findings"`
}

// ReviewedFile is a file of the comparison. Sum names the change that the model saw.
type ReviewedFile struct {
	Sum        string `json:"sum"`
	About      string `json:"about,omitempty"`
	Mechanical bool   `json:"mechanical,omitzero"`
}

// The findings that this change caused, that were there before it, and that hardly matter.
var findingLevels = []string{"important", "existing", "minor"}

type Finding struct {
	Path  string `json:"path"`
	Line  int    `json:"line"` // after the change; 0 is all of the file
	Level string `json:"level"`
	Text  string `json:"text"`
	Quote string `json:"quote,omitempty"` // the line as the model saw it, without the space around it
	State string `json:"state,omitempty"` // what the person did with it: "fix" or "skip"
}

// Reviewing is a review under way, or one that ended without a result: Failed says why.
type Reviewing struct {
	At       time.Time    `json:"at"` // when it began. It names it, too
	Range    string       `json:"range"`
	Provider string       `json:"provider"`
	Model    string       `json:"model"`
	Retry    *codex.Retry `json:"retry,omitempty"`
	Failed   string       `json:"failed,omitempty"`
}

// ReviewState is what the change view shows of it all.
type ReviewState struct {
	Reviewed
	Run *Reviewing `json:"run,omitempty"`
}

// reviews holds the one of each conversation that runs or failed. It also orders the changes of the files.
type reviews struct {
	sync.Mutex
	runs map[string]*reviewRun
}
type reviewRun struct {
	Reviewing
	cancel context.CancelCauseFunc
	done   chan struct{}
}

func readReviewed(dir string) (out Reviewed, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, ReviewFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

// changeReviewed edits the file of a conversation, and removes it when nothing is left in it.
func (e *Engine) changeReviewed(id string, edit func(*Reviewed) error) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	e.reviews.Lock()
	defer e.reviews.Unlock()
	was, err := readReviewed(c.Dir)
	if err == nil {
		err = edit(&was)
	}
	if err != nil {
		return err
	}
	path := filepath.Join(c.Dir, ReviewFile)
	if len(was.Seen) == 0 && was.Review == nil {
		if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(was)
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, raw, 0600)
}

func (e *Engine) reviewChanged(id string, run bool) {
	if e.ReviewChanged != nil {
		e.ReviewChanged(id, run)
	}
}

// ReviewState reads what the person has seen, the last review and the one that runs.
func (e *Engine) ReviewState(id string) (ReviewState, error) {
	var out ReviewState
	c, err := e.Store.Conversation(id)
	if err != nil {
		return out, err
	}
	e.reviews.Lock()
	defer e.reviews.Unlock()
	if run := e.reviews.runs[id]; run != nil {
		out.Run = new(run.Reviewing)
	}
	out.Reviewed, err = readReviewed(c.Dir)
	return out, err
}

// Reviewing is the review of a conversation that runs, if one does.
func (e *Engine) Reviewing(id string) *Reviewing {
	e.reviews.Lock()
	defer e.reviews.Unlock()
	if run := e.reviews.runs[id]; run != nil && run.Failed == "" {
		return new(run.Reviewing)
	}
	return nil
}

// Seen marks the change of a file, by its sum, as seen by the person, or without one as not seen.
func (e *Engine) Seen(id, path, sum string) error {
	err := e.changeReviewed(id, func(r *Reviewed) error {
		if sum == "" {
			delete(r.Seen, path)
			return nil
		}
		if r.Seen == nil {
			r.Seen = make(map[string]string)
		}
		r.Seen[path] = sum
		return nil
	})
	if err == nil {
		e.reviewChanged(id, false)
	}
	return err
}

// SettleFinding keeps what the person did with a finding of the review they saw.
func (e *Engine) SettleFinding(id string, at time.Time, n int, state string) error {
	if !slices.Contains([]string{"", "fix", "skip"}, state) {
		return lang.Errorf("알 수 없는 지적 상태: %q", state)
	}
	err := e.changeReviewed(id, func(r *Reviewed) error {
		if r.Review == nil || !r.Review.At.Equal(at) || n < 0 || n >= len(r.Review.Findings) {
			return ErrStale
		}
		r.Review.Findings[n].State = state
		return nil
	})
	if err == nil {
		e.reviewChanged(id, false)
	}
	return err
}

// CloseReview drops a review that ended. Nothing happens when another one came after it.
func (e *Engine) CloseReview(id string, at time.Time) error {
	e.reviews.Lock()
	if run := e.reviews.runs[id]; run != nil && run.Failed != "" && run.At.Equal(at) {
		delete(e.reviews.runs, id)
	}
	e.reviews.Unlock()
	err := e.changeReviewed(id, func(r *Reviewed) error {
		if r.Review != nil && r.Review.At.Equal(at) {
			r.Review = nil
		}
		return nil
	})
	if err == nil {
		e.reviewChanged(id, false)
	}
	return err
}

// Review has a model read what changed between two points. It goes on after this returns.
func (e *Engine) Review(ctx context.Context, id, between string, t config.ChatTarget) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	d, err := e.difference(ctx, id, between)
	if err != nil {
		return err
	}
	files, err := d.files(ctx)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return lang.Errorf("검토할 변경이 없습니다")
	}
	r := &reviewer{Engine: e, c: c, folder: projectFolder(c), d: d, files: files}
	if err := r.start(between, t); err != nil {
		return err
	}
	e.reviewChanged(id, true)
	return nil
}

func (r *reviewer) start(between string, t config.ChatTarget) error {
	e, id := r.Engine, r.c.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	if e.providerErr != nil {
		return e.providerErr
	}
	if e.chatModels == nil {
		return lang.Errorf("provider: 역할 설정 없음")
	}
	model, err := e.chatModels(t)
	if err != nil {
		return err
	}
	run := &reviewRun{Reviewing: Reviewing{Range: between, Provider: t.Provider, Model: t.Model, At: time.Now().UTC()}, done: make(chan struct{})}
	var ctx context.Context
	ctx, run.cancel = context.WithCancelCause(e.ctx)
	e.reviews.Lock()
	defer e.reviews.Unlock()
	if was := e.reviews.runs[id]; was != nil && was.Failed == "" {
		run.cancel(nil)
		return lang.Errorf("이미 검토하는 중입니다")
	}
	e.reviews.runs[id] = run
	e.wg.Go(func() {
		defer close(run.done)
		defer run.cancel(nil)
		window, err := model.Window(ctx, t.Provider, t.Model)
		if err == nil {
			err = r.run(ctx, model, window, func(ev session.Event) { e.reviewEvent(id, run, ev) })
		}
		e.endReview(ctx, id, run, r.found, err)
	})
	return nil
}

func (e *Engine) reviewEvent(id string, run *reviewRun, ev session.Event) {
	if ev.Delta != nil && (ev.Delta.Retry != nil || ev.Delta.Restart) {
		e.reviews.Lock()
		changed := ev.Delta.Retry != nil || run.Retry != nil
		run.Retry = ev.Delta.Retry
		e.reviews.Unlock()
		if changed {
			e.reviewChanged(id, false)
		}
	}
	if ev.Response == nil {
		return
	}
	if err := ev.CLICleanupError(); err != nil {
		e.cleanupNotice(id, err)
	}
	if ev.Response.Model != "" {
		e.reviews.Lock()
		run.Provider, run.Model = ev.Response.Provider, ev.Response.Model
		e.reviews.Unlock()
	}
	if err := e.Store.ConversationUsage(id, "review", *ev.Response); err != nil {
		run.cancel(err)
	}
}

// endReview keeps the result. One that the person or the end of the console stopped leaves nothing.
func (e *Engine) endReview(ctx context.Context, id string, run *reviewRun, found *Review, err error) {
	cause := context.Cause(ctx)
	if errors.Is(cause, context.Canceled) {
		err = nil
	} else if cause != nil {
		err = cause
	} else if err == nil {
		found.At, found.Range, found.Provider, found.Model = run.At, run.Range, run.Provider, run.Model
		err = e.changeReviewed(id, func(r *Reviewed) error { r.Review = found; return nil })
	}
	e.reviews.Lock()
	delete(e.reviews.runs, id)
	if err != nil {
		run.Retry, run.Failed = nil, store.Cut(e.language().Error(err), 2000)
		e.reviews.runs[id] = run
	}
	e.reviews.Unlock()
	e.reviewChanged(id, true)
}

// StopReview ends the review of a conversation and waits for it. Nothing happens when none runs.
func (e *Engine) StopReview(id string) {
	e.reviews.Lock()
	run := e.reviews.runs[id]
	e.reviews.Unlock()
	if run == nil {
		return
	}
	run.cancel(nil)
	<-run.done
}
