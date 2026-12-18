package taskloop

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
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
				b.WriteString("\n\n# 조율자의 결정 (최근 순, 상황·선택·근거)")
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
	if report.Submitted != nil {
		summary = report.Submitted.Summary
	}
	if rev := report.latest(); rev != nil && rev.Summary != "" {
		summary = rev.Summary
	}
	var b strings.Builder
	b.WriteString(briefExcerpt(summary, 1200))
	if len(report.ReadRanges) > 0 {
		b.WriteString("\n확인한 위치 (변경 전 줄 번호일 수 있음): " + jsonText(report.ReadRanges))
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
	return "\n\n# 구현자 보고 " + id + " (참고 자료, 검사 기록은 최근 순)\n" + b.String()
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
