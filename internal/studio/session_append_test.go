package studio

import (
	"reflect"
	"testing"
)

func TestSessionBriefingAppendsWithoutRewritingHistory(t *testing.T) {
	r := InvocationRequest{ID: "first", Content: []InvocationContent{{ID: "input", Kind: "text", Role: "user", Text: "original"}}}
	a := ContextMessage{Role: "user", Content: "CSV"}
	appendOwnerBriefing(&r, &a)
	first := cloneInvocationRequest(r)
	r.ID = "second"
	b := ContextMessage{Role: "user", Content: "JSON"}
	appendOwnerBriefing(&r, &b)
	if len(r.Content) != len(first.Content)+1 || !reflect.DeepEqual(first.Content, r.Content[:len(first.Content)]) {
		t.Fatal("new briefing rewrote or reordered delivered history")
	}
	appendOwnerBriefing(&r, &b)
	if len(r.Content) != len(first.Content)+1 {
		t.Fatal("same briefing was appended twice")
	}
	r.ID = "third"
	appendOwnerBriefing(&r, &a)
	if len(r.Content) != len(first.Content)+2 {
		t.Fatal("A to B to A correction was lost")
	}
	appendOwnerBriefing(&r, nil)
	if len(r.Content) != len(first.Content)+2 {
		t.Fatal("absence of new information removed history")
	}
}

func TestSessionActiveBaseStaysFixedUntilPaging(t *testing.T) {
	r := InvocationRequest{}
	work := contextTrailWorkFixture()
	if err := protectActiveWork(&r, &work); err != nil {
		t.Fatal(err)
	}
	before := cloneInvocationRequest(r)
	work.State.RemainingWork = []ActiveWorkEntry{{ID: "next", Value: "new requirement"}}
	work.Digest = activeWorkStateDigest(work.State)
	if err := protectActiveWork(&r, &work); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, r) {
		t.Fatal("ordinary state change rewrote the generation baseline")
	}
}
