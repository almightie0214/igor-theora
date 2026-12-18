package taskloop

import (
	"context"
	"slices"
)

type pieceEvent struct {
	piece, text string
}

func (r *run) publishLocked(id, text string) {
	r.pending = append(r.pending, pieceEvent{id, text})
	close(r.changed)
	r.changed = make(chan struct{})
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
		changed := r.changed
		r.mu.Unlock()
		if !waiting {
			return reject("no pending event or active piece to wait for")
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
	if res.err == nil && res.text == "ok" && a.wait {
		return r.wait(ctx, "")
	}
	return res
}

func (r *run) deliverAnswer(id, text, reason string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.findLocked(id)
	if p == nil || p.Status != "asking" {
		return reject("piece is not waiting for an answer")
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
		text += "\n근거: " + reason
	}
	ch <- text
	return output("ok", nil)
}
