package taskloop

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type pieceEvent struct {
	piece, text string
}

func (r *run) publishLocked(id, text string) {
	r.pending = append(r.pending, pieceEvent{id, text})
	r.wakeLocked()
}

func (r *run) wakeLocked() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// hearWords wakes the orchestrator from its wait when the person says something to the Task.
func (r *run) hearWords() error {
	told, err := fileio.CreateEvent(r.opts.Home, "told", r.task.ID, false)
	if err != nil {
		return err
	}
	r.workers.Go(func() {
		defer told.Close()
		for {
			if err := told.Wait(r.ctx); err != nil {
				if r.ctx.Err() != nil {
					return
				}
				if err := r.decide("decision", "harness", lang.Say("사람의 말을 듣지 못함"), lang.Say("조각이 끝나거나 물을 때 전함"), err.Error()); err != nil {
					r.abort(err)
				}
				return
			}
			r.mu.Lock()
			r.wakeLocked()
			r.mu.Unlock()
		}
	})
	return nil
}

func (r *run) wait(ctx context.Context, id string) toolResult {
	for {
		r.mu.Lock()
		i := slices.IndexFunc(r.pending, func(e pieceEvent) bool { return id == "" || e.piece == id })
		if i >= 0 {
			text := r.pending[i].text
			r.pending = slices.Delete(r.pending, i, i+1)
			r.mu.Unlock()
			return output(text, nil)
		}
		p := r.findLocked(id)
		waiting := (id == "" && r.activeLocked()) || (p != nil && p.Report == nil)
		changed, running := r.changed, r.runningLocked()
		r.mu.Unlock()
		if !waiting {
			return reject(lang.Say("no pending event or active piece to wait for"))
		}
		// What the person said follows this result, as it does any other.
		if told, err := r.opts.Store.Told(r.task.ID); err != nil {
			return output("", err)
		} else if told {
			return output(jsonText(map[string]any{"human": lang.Say("사람의 말이 와 있습니다. 이 결과에 이어서 전합니다."), "running": running}), nil)
		}
		select {
		case <-ctx.Done():
			return output("", ctx.Err())
		case <-changed:
		}
	}
}

func (r *run) ask(ctx context.Context, p *piece, question string) toolResult {
	r.mu.Lock()
	if err := ctx.Err(); err != nil { // stopped meanwhile
		r.mu.Unlock()
		return output("", err)
	}
	ch := make(chan string, 1)
	p.Question, p.Status, p.reply = question, "asking", ch
	err := r.opts.Store.PieceStatus(r.task.ID, p.ID, p.Status)
	if err == nil {
		err = r.saveLocked()
	}
	if err == nil {
		r.publishLocked(p.ID, jsonText(map[string]string{"piece": p.ID, "question": question}))
	}
	r.mu.Unlock()
	if err != nil {
		r.abort(err)
		return output("", err)
	}
	select {
	case text := <-ch:
		return toolResult{text: text, instruction: "orchestrator"}
	case <-ctx.Done():
		return output("", ctx.Err())
	}
}
func (r *run) answer(ctx context.Context, a toolArgs) toolResult {
	res := r.deliverAnswer(a.values["piece"], a.values["text"], a.values["reason"])
	if res.err == nil && !res.rejected && a.wait {
		return r.wait(ctx, "")
	}
	return res
}

func (r *run) deliverAnswer(id, text, reason string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.findLocked(id)
	if p == nil || p.Status != "asking" {
		return reject(lang.Say("piece is not waiting for an answer"))
	}
	if reason != "" {
		if err := r.decideLocked("decision", "orchestrator", p.Question, text, reason); err != nil {
			return output("", err)
		}
	}
	if err := r.opts.Store.PieceStatus(r.task.ID, id, "running"); err != nil {
		return output("", err)
	}
	ch := p.reply
	p.Status, p.Question, p.reply = "running", "", nil
	if err := r.saveLocked(); err != nil {
		return output("", err)
	}
	if reason != "" {
		text += "\n" + lang.Say("근거: %s", reason)
	}
	ch <- text
	return output("ok", nil)
}
