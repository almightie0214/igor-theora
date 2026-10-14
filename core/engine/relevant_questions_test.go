package engine

import (
	"fmt"
	"strings"
	"testing"
)

func TestRelevantRankedQuestionSummaries(t *testing.T) {
	t.Parallel()
	f, j := relevantFixture(t)
	var paths []string
	for i := 0; i < 21; i++ {
		name := fmt.Sprintf("src/f%02d.go", i)
		paths = append(paths, name)
		if i >= 12 {
			f.write(name, "package src\nfunc Check() {}\n")
		}
	}
	f.commit(nil)
	f.moveMain("HEAD")
	a := prepareRelevant(t, f, strings.Join(paths, " ")+strings.Repeat("字", 7000))
	note := relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
	if j.calls != 1 || len(j.questions) != 21 || len([]rune(j.state)) != 6000 || !strings.HasPrefix(j.state, "# Task / Goal\n") || note.Candidates != 21 || note.Selection != "ranked" {
		t.Fatalf("ranked input: note=%+v questions=%d state=%d", note, len(j.questions), len([]rune(j.state)))
	}
	for _, q := range j.questions {
		if !relevantCandidate(q.ID) || strings.Contains(q.Instructions, "SECRET") || strings.Contains(q.Instructions, "Secret string") {
			t.Fatalf("unsafe question: %+v", q)
		}
	}
	if len(sectionPaths(a.packet.RelevantFiles)) != 5 || strings.Contains(a.packet.RelevantFiles, "SECRET") {
		t.Fatalf("ranked section: %s", a.packet.RelevantFiles)
	}
}
