package studio

import (
	"strings"
	"testing"
)

func TestCodexEmptyOutputTerminal(t *testing.T) {
	for _, status := range []string{"completed", "failed", "incomplete"} {
		raw := `data: {"type":"response.created","response":{"id":"r","status":"in_progress"}}` + "\n\n" + `data: {"type":"response.` + status + `","response":{"id":"r","status":"` + status + `","output":[]}}` + "\n\n"
		if _, err := DecodeCodexInvocation(codecRequest(), []byte(raw)); err != nil {
			t.Fatal(status, err)
		}
	}
}
func TestCodexActiveFailureTerminal(t *testing.T) {
	for _, status := range []string{"failed", "incomplete"} {
		for _, count := range []int{3, 7} {
			frames := strings.Split(codecStream(), "\n\n")
			raw := strings.Join(frames[:count], "\n\n") + "\n\n" + `data: {"type":"response.` + status + `","response":{"id":"r1","status":"` + status + `","output":[],"usage":{"output_tokens":7}}}` + "\n\n"
			out, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
			if err != nil {
				t.Fatal(status, count, err)
			}
			if len(out.Mappings) != 0 || *out.Result.Usage.Output.Value != 7 || out.Result.Terminal.Evidence != "r1/response."+status {
				t.Fatal("lost failure evidence")
			}
			for _, c := range out.Result.Content {
				if c.Call != nil {
					t.Fatal("partial tool promoted")
				}
			}
			if _, _, err = CanonicalInvocationEvidence(codecRequest(), out.Events); err != nil {
				t.Fatal(err)
			}
		}
	}
}
func TestCodexTextMirrorOrder(t *testing.T) {
	added := `data: {"type":"response.content_part.added","output_index":0,"content_index":0,"item_id":"m1","part":{"type":"output_text","text":""}}`
	done := `data: {"type":"response.output_text.done","output_index":0,"content_index":0,"item_id":"m1","text":"the answer"}`
	partDone := `data: {"type":"response.content_part.done","output_index":0,"content_index":0,"item_id":"m1","part":{"type":"output_text","text":"the answer"}}`
	f := strings.Split(codecStream(), "\n\n")
	for _, row := range []struct {
		before, after string
		valid         bool
	}{
		{added, done + "\n\n" + partDone, true},
		{added + "\n\n" + added, done, false},
		{added, partDone + "\n\n" + done, false},
		{added, done + "\n\n" + partDone + "\n\n" + partDone, false},
		{added, done + "\n\n" + added, false},
		{added, strings.Replace(done, "the answer", "wrong", 1), false},
	} {
		raw := strings.Join(f[:2], "\n\n") + "\n\n" + row.before + "\n\n" + f[2] + "\n\n" + row.after + "\n\n" + strings.Join(f[3:], "\n\n")
		_, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
		if (err == nil) != row.valid {
			t.Fatal(row, err)
		}
	}
}
func TestCodexMirrorClosedRejectsDeltaAndDuplicate(t *testing.T) {
	for _, row := range []struct {
		at   int
		done string
	}{
		{3, `data: {"type":"response.output_text.done","output_index":0,"content_index":0,"item_id":"m1","text":"the answer"}`},
		{7, `data: {"type":"response.function_call_arguments.done","output_index":1,"item_id":"f1","arguments":"{\"path\":\"x\"}"}`},
	} {
		frames := strings.Split(codecStream(), "\n\n")
		for _, extra := range []string{row.done, frames[row.at-1]} {
			raw := strings.Join(frames[:row.at], "\n\n") + "\n\n" + row.done + "\n\n" + extra + "\n\n" + strings.Join(frames[row.at:], "\n\n")
			if _, err := DecodeCodexInvocation(codecRequest(), []byte(raw)); err == nil {
				t.Fatal("closed mirror accepted")
			}
		}
	}
}
