package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Refused names the attachments a provider would not take. The session took them
// out of its record, so no later request carries them.
type Refused struct {
	PDFs   []string // File names, in the order the person attached them.
	Images int
	Cause  string // The provider's rejection of the request that carried them.
}

// Line is the notice a person reads.
func (r Refused) Line() *lang.Text {
	var what lang.List
	if len(r.PDFs) > 0 {
		what = append(what, fmt.Errorf("PDF %s", strings.Join(r.PDFs, ", ")))
	}
	if r.Images > 0 {
		what = append(what, lang.Textf("그림 %d장", r.Images))
	}
	return lang.Textf("모델 제공자가 받지 않아 기록에서 뺌: %w · %s", what, r.Cause)
}

// refusal is the transcript form: every item before its row lost these kinds.
type refusal struct {
	PDF    bool `json:"pdf,omitzero"`
	Images bool `json:"images,omitzero"`
}

type refusalRow struct {
	id int
	refusal
}

const refusedPDF = "모델 제공자가 이 PDF를 받지 않아 내용이 전달되지 않았습니다."

// strip returns the item without the refused kinds. A line in their place tells
// the model what the person attached and that it never arrived.
func (k refusal) strip(item codex.Item, out *Refused) codex.Item {
	isPDF := func(f codex.File) bool { return f.Mime == codex.MimePDF }
	if k.PDF && slices.ContainsFunc(item.Files, isPDF) {
		item.Files = slices.Clone(item.Files)
		for i, f := range item.Files {
			if isPDF(f) {
				out.PDFs = append(out.PDFs, f.Name)
				item.Files[i] = codex.File{Name: f.Name, Mime: codex.MimeText, Data: []byte(refusedPDF)}
			}
		}
	}
	if k.Images && len(item.Images) > 0 {
		out.Images += len(item.Images)
		item.Text = strings.TrimPrefix(fmt.Sprintf("%s\n[그림 %d장은 모델 제공자가 받지 않아 전달되지 않았습니다.]", item.Text, len(item.Images)), "\n")
		item.Images = nil
	}
	return item
}

func (k refusal) stripAll(items []codex.Item, out *Refused) []codex.Item {
	stripped := make([]codex.Item, len(items))
	for i, item := range items {
		stripped[i] = k.strip(item, out)
	}
	return stripped
}

// withoutRefused applies the refusals recorded after a transcript row to its item.
func (t *transcript) withoutRefused(id int, item codex.Item) codex.Item {
	for _, r := range t.refusals {
		if id < r.id {
			item = r.strip(item, new(Refused))
		}
	}
	return item
}

// attachmentRefused reports a provider turning the request itself down. An
// overloaded or failing provider, a bad login and a full window are other answers.
func attachmentRefused(err error) bool {
	var rejected *codex.ErrRequestRejected
	if !errors.As(err, &rejected) {
		return false
	}
	switch rejected.Status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// retryWithout resends a rejected request without its PDFs, then without its
// pictures, then without both. They leave the record only when the provider takes
// the request without them. Otherwise the record stays whole and the first
// rejection stands.
func (s *conversation) retryWithout(ctx context.Context, first codex.Response, firstIDs []int, cause error) (codex.Response, []int, error) {
	tail, memory := s.tail, s.memory
	for _, kinds := range []refusal{{PDF: true}, {Images: true}, {PDF: true, Images: true}} {
		out := Refused{Cause: cause.Error()}
		s.tail, s.memory = kinds.stripAll(tail, &out), kinds.stripAll(memory, &out)
		if (kinds.PDF && len(out.PDFs) == 0) || (kinds.Images && out.Images == 0) {
			continue
		}
		req := s.modelRequest()
		resp, err := s.call(ctx, req, s.runCLI)
		if err == nil {
			// The row precedes the reply, so a restart reads the record as the provider took it.
			id := s.log.writeEntry(entry[any]{Source: "refused", Refusal: &kinds})
			s.log.refusals = append(s.log.refusals, refusalRow{id, kinds})
			s.record(Event{Refused: &out})
		}
		s.observe(resp, err, false)
		ids := s.recordModel(resp, err)
		if err == nil {
			return resp, ids, nil
		}
		if !attachmentRefused(err) || ctx.Err() != nil {
			s.tail, s.memory = tail, memory
			return resp, ids, err
		}
	}
	s.tail, s.memory = tail, memory
	return first, firstIDs, cause
}
