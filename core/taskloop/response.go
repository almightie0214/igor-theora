package taskloop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) recordResponse(piece, role, path string, e session.Event) error {
	resp := e.Response
	data := struct {
		Status string        `json:"status"`
		Tried  []codex.Tried `json:"tried,omitempty"`
		*codex.FailureDetail
	}{Status: cmp.Or(resp.Status, "completed"), Tried: resp.Tried}
	summary := lang.Say("%s/%s %s, %d items", resp.Provider, resp.Model, store.StateText(data.Status), len(resp.Items))
	switch {
	case errors.Is(e.Err, context.Canceled):
		data.Status, summary = "canceled", lang.Say("모델 요청 취소")
	case e.Err != nil:
		data.Status = "failed"
		data.FailureDetail = &codex.DescribeFailure(e.Err).FailureDetail
		summary = data.Meaning
	case len(resp.Tried) != 0:
		// Every attempt before the answer, with why it did not answer.
		var steps []string
		for _, t := range resp.Tried {
			steps = append(steps, fmt.Sprintf("%s/%s · %s", cmp.Or(t.Account, t.Provider), t.Model, t.Meaning))
		}
		summary = fmt.Sprintf("%s → %s/%s", strings.Join(steps, " → "), resp.Account, resp.Model)
	}
	kind := "model_response"
	if e.Memo {
		kind = "memo_" + kind
	}
	return r.opts.Store.Event(r.task.ID, r.round, piece, role, kind, summary, path, data)
}
