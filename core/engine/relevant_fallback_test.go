package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestRelevantFallbackUsesNames(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"off", "error", "missing", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, a, _ := newJudgeInput(t, "t1")
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
			a.task.Touches = []string{"src/f19.go"}
			var names []string
			for i := 0; i < 21; i++ {
				names = append(names, fmt.Sprintf("f%02d.go", i))
			}
			// The high bonus and non-finding direct target must not lead fallback.
			a.task.Spec = "src/f19.go " + strings.Join(names, " ")
			j := &testJudge{run: func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				if mode == "error" {
					return nil, errors.New("judge failed")
				}
				answers := map[string]float64{}
				for _, q := range qs {
					answers[q.ID] = .9
				}
				if mode == "missing" {
					delete(answers, qs[0].ID)
				}
				if mode == "invalid" {
					answers[qs[0].ID] = 2
				}
				return answers, nil
			}}
			f.deps.Judge = j
			if mode == "off" {
				f.deps.Judge = nil
			}
			f.e = New(f.deps)
			seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[{"file":"src/f20.go"}]}`)
			_, note := prepareJudge(t, f, a)
			want := []string{"src/f20.go", "src/f00.go", "src/f01.go", "src/f02.go", "src/f03.go"}
			reason, calls := "judge_error", 1
			if mode == "off" {
				reason, calls = "judge_off", 0
			}
			if !reflect.DeepEqual(note.Paths, want) || !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), want) || note.Selection != reason || j.calls != calls || len(note.Probabilities) != 0 {
				t.Fatalf("fallback: %+v calls=%d", note, j.calls)
			}
		})
	}
}
