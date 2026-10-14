package engine

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func checkTargetAudit(t *testing.T, f *fixture, note *relevantNote, findings, selected, calls int) {
	if note.Truncated != max(0, findings-selected) {
		t.Fatalf("finding truncation: %+v", note)
	}
	rows, err := f.db.JudgeUsageBy(f.ctx, "")
	if err != nil || calls == 0 && (len(rows) != 0 || note.Input != nil) {
		t.Fatalf("uncalled judge recorded usage: %v %v", rows, err)
	}
}

func TestRelevantNoTargetsSkipsJudge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		named, findings int
	}{
		{"none", 0, 0}, {"spec_only", 1, 0}, {"ranked", 21, 1},
		{"six_findings", 21, 6}, {"twenty", 20, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, a, j := newJudgeInput(t, "t1")
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
			a.base = f.head()
			a.task.Touches, a.task.Allowed = nil, nil
			var paths, findings []string
			for i := 0; i < tc.named; i++ {
				paths = append(paths, fmt.Sprintf("src/f%02d.go", i))
			}
			a.task.Spec = "Check behavior " + strings.Join(paths, " ")
			for i := 0; i < tc.findings; i++ {
				findings = append(findings, fmt.Sprintf(`{"file":"src/f%02d.go"}`, 20-i))
			}
			if len(findings) > 0 {
				seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[`+strings.Join(findings, ",")+`]}`)
			}
			_, note := prepareJudge(t, f, a)
			want, reason, calls := paths, "explicit", 0
			if tc.named == 0 {
				reason = "no_targets"
			} else if tc.named > 20 {
				calls, reason = 1, "ranked"
				want = []string{}
				for i := 0; i < min(5, tc.findings); i++ {
					want = append(want, fmt.Sprintf("src/f%02d.go", 20-i))
				}
				want = append(want, paths[:5-len(want)]...)
			}
			if !reflect.DeepEqual(note.Paths, want) || note.Selection != reason || len(j.calls) != calls || !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), want) {
				t.Fatalf("selection=%+v calls=%d want=%v %s", note, len(j.calls), want, reason)
			}
			checkTargetAudit(t, f, note, tc.findings, len(want), calls)
		})
	}
}
