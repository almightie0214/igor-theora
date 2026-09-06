package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProgressLeaseLongRunAndRepetition(t *testing.T) {
	for _, mode := range []string{"progress", "repeat", "whitespace"} {
		t.Run(mode, func(t *testing.T) {
			s, c, port := loopFixture(t)
			c.Progress = ProgressPolicy{Revision: "fixture-v1", WindowSteps: 2}
			n := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n++
				if n > 55 {
					replyLoop(w, reviewTerminal)
					return
				}
				path := fmt.Sprintf("file-%d", n)
				content := fmt.Sprintf("fact-%d", n)
				if mode == "repeat" {
					path = "missing"
					replyLoop(w, `{"kind":"tool","tool":{"name":"workspace.read","path":"`+path+`","limit":10}}`)
					return
				}
				if mode == "whitespace" {
					content = "same" + strings.Repeat(" ", n)
				}
				replyLoop(w, fmt.Sprintf(`{"kind":"tool","tool":{"name":"workspace.write","path":%q,"content":%q}}`, path, content))
			}))
			defer server.Close()
			r, err := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "progress" {
				if r.Outcome != "completed" || n != 56 || r.Progress.Generation < 25 {
					t.Fatalf("%+v calls=%d", r, n)
				}
			} else if r.Outcome != "no_progress" || n > 10 || r.Progress.Action != "suspend" {
				t.Fatalf("%+v calls=%d", r, n)
			}
			reopened, err := OpenStore(context.Background(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			checkpoint, err := reopened.ProgressCheckpoint(context.Background(), c.Lane, c.Run, r.Progress.Step)
			if err != nil || checkpoint != r.Progress {
				t.Fatalf("checkpoint %+v %v", checkpoint, err)
			}
			foreign := c.Lane
			foreign.Agent = "foreign"
			if _, err = reopened.ProgressCheckpoint(context.Background(), foreign, c.Run, r.Progress.Step); err == nil {
				t.Fatal("foreign checkpoint exposed")
			}
		})
	}
}
