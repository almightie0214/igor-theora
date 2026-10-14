package agent

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestRoundMessageImages(t *testing.T) {
	t.Parallel()
	for _, attached := range []bool{false, true} {
		name := "text"
		if attached {
			name = "image"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, p := testSpec(t, response(call("reply", `{"text":"done"}`)))
			s.Role = "designer"
			s.Prior = &Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: "prior"}, {Kind: "message", Role: "assistant", Text: "answer"}}}
			s.RoundMessage = "# Turn\nnext message"
			if attached {
				s.RoundImages = []codex.Image{{Mime: "image/png", Data: []byte{0, 255}}}
			}
			events := captureRequestEvents(&s)
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || len(p.requests) != 1 {
				t.Fatalf("kind=%s requests=%d error=%v", r.Kind, len(p.requests), err)
			}
			items := p.requests[0].Items
			want := codex.Item{Kind: "message", Role: "user", Text: s.RoundMessage, Images: s.RoundImages}
			if len(items) != 3 || !reflect.DeepEqual(items[:2], s.Prior.Items) || !reflect.DeepEqual(items[2], want) {
				t.Fatalf("round message or prior changed: %+v", items)
			}
			assertRequestRecords(t, *events, p.requests)
		})
	}
}
