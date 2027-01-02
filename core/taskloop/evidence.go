package taskloop

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

// Only completed reports are immutable. The final gate supplies its own decisions.
func (r *run) sharedEvidence(exclude string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	if exclude != "" {
		for _, d := range slices.Backward(r.decisions) {
			if d.Actor != "orchestrator" {
				continue
			}
			if b.Len() == 0 {
				b.WriteString(lang.Say("\n\n# 총괄 모델의 결정 (최근 순, 상황·선택·근거)"))
			}
			b.WriteString("\n" + briefExcerpt(jsonText([]string{d.Situation, d.Choice, d.Reason}), 1600))
			if b.Len() >= 4000 {
				break
			}
		}
	}
	start := b.Len()
	for _, p := range slices.Backward(r.pieces) {
		if p.ID != exclude && p.Report != nil && p.Status == "done" {
			b.WriteString(p.Report.evidence(p.ID))
			if b.Len()-start >= 6000 {
				break
			}
		}
	}
	return b.String()
}

func briefExcerpt(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "…"
}

func (report *pieceReport) evidence(id string) string {
	summary := report.Summary
	if rev := report.latest(); rev != nil && rev.Summary != "" {
		summary = rev.Summary
	}
	var b strings.Builder
	b.WriteString(briefExcerpt(summary, 1200))
	if len(report.ReadRanges) > 0 {
		b.WriteString(lang.Say("\n확인한 위치 (변경 전 줄 번호일 수 있음): %s", jsonText(report.ReadRanges)))
	}
	for _, c := range slices.Backward(report.Commands) {
		if !c.Verify || c.Exit == nil || len(c.Command)+len(c.Dir) > 1200 {
			continue
		}
		line := jsonText(c)
		if b.Len()+len(line) > 3000 {
			break
		}
		b.WriteString("\n" + line)
	}
	if b.Len() == 0 {
		return ""
	}
	return lang.Say("\n\n# 작업 모델 보고 %s (참고 자료, 검사 기록은 최근 순)\n%s", id, b.String())
}

type sourceRange struct {
	Path  string `json:"path"`
	First int    `json:"first"`
	Last  int    `json:"last"`
}

// Keep one recent location per file, not the possibly stale source text.
func (p *pieceReport) noteRange(path string, first, last int) {
	if !filepath.IsLocal(path) || len(path) > 160 {
		return
	}
	path = filepath.ToSlash(filepath.Clean(path))
	p.ReadRanges = slices.DeleteFunc(p.ReadRanges, func(v sourceRange) bool { return v.Path == path })
	p.ReadRanges = append(p.ReadRanges, sourceRange{path, first, last})
	if len(p.ReadRanges) > 5 {
		p.ReadRanges = p.ReadRanges[1:]
	}
}

// The review number identifies the completion across a restart.
type pieceCompletion struct {
	ID     string `json:"piece"`
	Rounds []int  `json:"rounds"`
	Status string `json:"status"`
	Report struct {
		End          string                `json:"end_snapshot"`
		Changes      changeSummary         `json:"changes"`
		Summary      string                `json:"summary,omitempty"`
		Detail       string                `json:"detail,omitempty"`
		Tokens       int                   `json:"tokens"`
		LastInput    int                   `json:"last_input,omitzero"`
		Commands     []commandFact         `json:"commands,omitempty"`
		Review       int                   `json:"review,omitzero"`
		Dispositions []session.Disposition `json:"dispositions,omitempty"`
		Checks       []session.CauseCheck  `json:"checks,omitempty"`
	} `json:"report"`
}

func (p *piece) completion() string {
	event := pieceCompletion{ID: p.ID, Rounds: p.Rounds, Status: p.Status}
	src, dst := p.Report, &event.Report
	dst.End, dst.Changes, dst.Summary, dst.Detail = src.End, src.Changes, src.Summary, src.Detail
	dst.Tokens, dst.LastInput = src.Tokens, src.LastInput
	dst.Commands = completionCommands(src.Commands)
	if dst.Review = src.generation(); dst.Review > 0 {
		rev := src.Reviews[dst.Review-1]
		for _, d := range rev.Dispositions {
			d.Cause, d.Reason = "", briefExcerpt(d.Reason, 300)
			dst.Dispositions = append(dst.Dispositions, d)
		}
		for _, c := range rev.Checks {
			c.Reason = briefExcerpt(c.Reason, 300)
			dst.Checks = append(dst.Checks, c)
		}
	}
	return jsonText(event)
}

func completionCommands(commands []commandFact) []commandFact {
	seen := map[[2]string]bool{}
	var recent []commandFact
	for _, c := range slices.Backward(commands) {
		key := [2]string{c.Dir, c.Command}
		if seen[key] || !c.Verify && c.Stopped == "" && (c.Exit == nil || *c.Exit == 0) {
			continue
		}
		seen[key] = true
		c.Command, c.Dir = briefExcerpt(c.Command, 512), briefExcerpt(c.Dir, 256)
		c.Error, c.Stopped = briefExcerpt(c.Error, 256), briefExcerpt(c.Stopped, 128)
		recent = append(recent, c)
		if len(recent) == 8 {
			break
		}
	}
	slices.Reverse(recent)
	return recent
}
