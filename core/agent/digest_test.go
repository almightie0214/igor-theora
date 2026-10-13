package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubmitDigestRejectedThenAccepted(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t,
		response(call("submit_digest", `{"content":"first"}`)),
		response(call("submit_digest", `{"content":"second"}`)))
	s.Role = "curator"
	var checked []string
	s.CheckDigest = func(text string) error {
		checked = append(checked, text)
		if text == "first" {
			return errors.New("wrong through")
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit_digest" || r.Digest == nil || r.Digest.Content != "second" || len(p.requests) != 2 {
		t.Fatalf("accepted result: %+v %v", r, err)
	}
	if len(checked) != 2 || checked[0] != "first" || checked[1] != "second" {
		t.Fatalf("checked submissions: %v", checked)
	}
	want := "submit_digest rejected: wrong through. Fix it and call submit_digest again."
	items := p.requests[1].Items
	if items[len(items)-1].Output != want {
		t.Fatalf("rejection tool result: %+v", items)
	}
}

func TestSubmitDigestRejectedUntilBudget(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t,
		response(call("submit_digest", `{"content":"first"}`)),
		response(call("submit_digest", `{"content":"second"}`)),
		response(call("submit_digest", `{"content":"unprocessed"}`)))
	s.Role = "curator"
	var checked []string
	s.CheckDigest = func(text string) error {
		checked = append(checked, text)
		return errors.New("wrong through")
	}
	s.Limits.MaxTotalTokens = 2
	for i := range p.responses {
		p.responses[i].Usage.Output = 1
	}
	r, err := Run(context.Background(), s)
	assertFailure(t, err, "budget_exhausted")
	if r.Kind != "" || r.Digest != nil || r.RejectedDigest == nil || r.RejectedDigest.Content != "second" || len(p.requests) != 3 {
		t.Fatalf("rejected-only result: %+v", r)
	}
	if len(checked) != 2 || checked[0] != "first" || checked[1] != "second" {
		t.Fatalf("checked submissions: %v", checked)
	}
	items := p.requests[2].Items
	if !strings.HasPrefix(items[len(items)-1].Output, "submit_digest rejected:") {
		t.Fatalf("rejection tool result: %+v", items)
	}
}

func TestSubmitDigestEndsRun(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit_digest", `{"content":"<!-- theora-lessons through=20 -->\n# Lessons\nNew digest\n"}`), call("write_file", `{"path":"bad","content":"bad"}`)))
	s.Role = "curator"
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit_digest" || r.Digest == nil || !strings.Contains(r.Digest.Content, "through=20") || r.Submit != nil || len(p.requests) != 1 {
		t.Fatalf("digest result: %+v %v", r, err)
	}
	if len(p.requests[0].Tools) != 1 || p.requests[0].Tools[0].Name != "submit_digest" || strings.Contains(p.requests[0].Instructions, "End with submit (implementer)") {
		t.Fatal("wrong digest tools or instructions")
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "bad")); !os.IsNotExist(err) {
		t.Fatalf("executed trailing call: %v", err)
	}
}

func TestCuratorDeniesWorktreeAndOtherTerminalTools(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"write_file", "read_file", "run", "submit", "submit_review", "ask_user"} {
		t.Run(name, func(t *testing.T) {
			s, p := testSpec(t, response(call(name, `{"path":"bad","content":"bad"}`)), response(call("submit_digest", `{"content":"output"}`)))
			s.Role = "curator"
			r, err := Run(context.Background(), s)
			if err != nil || r.Digest == nil || len(p.requests) != 2 {
				t.Fatalf("result: %+v %v", r, err)
			}
			items := p.requests[1].Items
			if !strings.Contains(items[len(items)-1].Output, "tool_denied") {
				t.Fatal("did not deny unsupported tool")
			}
			if _, err := os.Stat(filepath.Join(s.Worktree, "bad")); !os.IsNotExist(err) {
				t.Fatalf("mutated worktree: %v", err)
			}
		})
	}
}

func TestSubmitDigestRejectsMalformedArguments(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`null`, `{"content":2}`, `{"content":"output","extra":true}`, `{"content":"output"} {}`} {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("submit_digest", raw)), response(call("submit_digest", `{"content":"output"}`)))
			s.Role = "curator"
			r, err := Run(context.Background(), s)
			if err != nil || r.Digest == nil || len(p.requests) != 2 {
				t.Fatalf("result: %+v %v", r, err)
			}
			items := p.requests[1].Items
			if !strings.Contains(items[len(items)-1].Output, "submit_digest rejected") {
				t.Fatal("accepted malformed output")
			}
		})
	}
}
