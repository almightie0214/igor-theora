package gate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

var finalReviewPrompt = lang.Load("final-review.md")

func reviewFacts(in Input, v Verdict, network json.RawMessage, l lang.Language) ([]byte, error) {
	times := struct {
		Current  CheckTimes `json:"current_check_times"`
		Previous any        `json:"previous_pass_check_times"`
	}{v.Times, l.Say("이전 통과 없음")}
	if in.PreviousTimes != nil {
		times.Previous = in.PreviousTimes
	}
	return json.Marshal(struct {
		CheckConflict string     `json:"check_conflict,omitempty"`
		Decisions     []Decision `json:"decisions"`
		Checks        []CheckResult
		Skipped       []string `json:"skipped_checks"`
		Flags         []Flag
		CheckTimes    any               `json:"check_times"`
		PriorFindings []session.Finding `json:"previous_findings,omitempty"`
		Network       json.RawMessage   `json:"network,omitempty"`
		PieceReports  json.RawMessage   `json:"piece_reports,omitempty"`
	}{
		Network: network, Decisions: in.Decisions, Checks: v.Checks, Skipped: v.Skipped, Flags: v.Flags, CheckTimes: times,
		CheckConflict: in.CheckConflict, PriorFindings: in.PreviousFindings, PieceReports: json.RawMessage(in.PieceReports),
	})
}

func (d Deps) review(ctx context.Context, dir string, in Input, patch []byte, v Verdict) (ReviewResult, error) {
	network := d.Network()
	facts, err := reviewFacts(in, v, network, lang.Current())
	if err != nil {
		return ReviewResult{}, err
	}
	turn := in.Base + "/" + in.Candidate
	if in.CheckConflict != "" {
		// Never replay a verdict for a different claim or a fresh set of failures.
		// Localized flag descriptions and the label for absent check times are not evidence.
		identity := facts
		if lang.Current() != lang.Korean {
			v.Flags = slices.Clone(v.Flags)
			for i, f := range v.Flags {
				v.Flags[i].Detail = f.detail(lang.Korean)
			}
			identity, err = reviewFacts(in, v, network, lang.Korean)
			if err != nil {
				return ReviewResult{}, err
			}
		}
		turn += fmt.Sprintf("/%x", sha256.Sum256(identity))
	}
	inline := session.InlineReviewPatch(patch)
	s := session.Session{WorkDir: dir, TaskBrief: in.TaskBrief,
		ReviewTurn: turn, ReviewPatchBytes: len(inline),
		ReviewPrompt: strings.TrimSuffix(finalReviewPrompt.Text(), "\n") + lang.Say("\n\n# Task and gate evidence\n") + string(facts) + lang.Say("\n\n# Base to candidate diff\n") + inline,
		Tools:        session.Tools{Findings: in.PreviousFindings}}
	var w Worker
	var cache string
	s.Tools.OpenExecutor = func() (session.Executor, error) {
		var err error
		w, cache, err = d.Start(ctx, dir, true)
		return w, err
	}
	res, err := d.Session(ctx, s)
	if w != nil {
		err = errors.Join(err, w.Close(), fileio.RemoveAll(cache))
	}
	if err != nil {
		return ReviewResult{}, err
	}
	if res.Report == nil {
		return ReviewResult{Reason: lang.Say("reviewer returned no verdict (%s)", res.Reason)}, nil
	}
	return ReviewResult{Findings: res.Report.Findings}, nil
}
