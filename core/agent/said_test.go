package agent

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestDesignerSaid(t *testing.T) {
	text := func(s string) codex.Item { return codex.Item{Kind: "message", Role: "assistant", Text: s} }
	s, _ := testSpec(t,
		response(text("먼저 초안을 저장합니다"), call("save_draft", `{"id":"D-1"}`)),
		response(call("save_draft", `{"id":"D-1"}`)),
		response(text("# 본문"), call("reply", `{"text":"위에 적었습니다"}`)))
	s.Role, s.Design = "designer", &draftRecorder{out: "saved D-1 revision 2"}
	r, err := Run(t.Context(), s)
	want := ReplyResult{Action: "reply", Text: "# 본문\n\n위에 적었습니다", Said: []string{"먼저 초안을 저장합니다"}}
	if err != nil || r.Reply == nil || !reflect.DeepEqual(*r.Reply, want) {
		t.Fatalf("reply=%+v error=%v", r.Reply, err)
	}
}
