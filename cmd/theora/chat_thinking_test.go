package main_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// thoughts are the summaries of the model's thinking that a person can open, oldest first.
func (c *testConsole) thoughts(path string) []string {
	c.t.Helper()
	var texts []string
	for _, i := range c.view(path).Items {
		for _, s := range i.Calls {
			if s.Kind != "think" {
				continue
			}
			if s.Text != "" || s.Start.IsZero() || s.End.Before(s.Start) {
				c.t.Errorf("a line of thinking: %+v", s)
			}
			var d conversation.StepDetail
			c.get(path+"/steps/"+strconv.FormatInt(s.ID, 10), &d)
			texts = append(texts, d.Output)
		}
	}
	return texts
}

// While the model thinks the screen says so, with the heading of what it is at. Afterwards the summary can be read
// where the thinking was, and what a broken attempt thought is not there.
func TestChatThinking(t *testing.T) {
	t.Parallel()
	const q = "Which chapter comes first?"
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "chapters.txt"), "Harbor\nOrchard")
	attempt := testdir.Sequence("broken", "whole", "answer")
	finish := make(chan struct{})
	ready := testdir.ModelHandler(t, testdir.Fixed(testdir.Text("Ready.")))
	home, profile := configuredHome(t)
	c := startConsole(t, home, profile, testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if !bytes.Contains(raw, []byte(q)) {
			ready(w, r)
			return
		}
		send := func(lines ...string) {
			for _, line := range lines {
				fmt.Fprintf(w, "data: %s\n\n", line)
			}
			http.NewResponseController(w).Flush()
		}
		step, _ := attempt()
		if step == "answer" {
			testdir.WriteModelResponse(t, w, testdir.Text("Harbor."))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send(`{"type":"response.output_item.added","item":{"type":"reasoning"}}`, `{"type":"response.reasoning_summary_part.added","summary_index":0}`)
		if step == "broken" {
			send(`{"type":"response.reasoning_summary_text.delta","delta":"Lost."}`, `{"type":"response.output_item.done","item":{"type":"reasoning","summary":[]}}`)
			panic(http.ErrAbortHandler)
		}
		send(`{"type":"response.reasoning_summary_text.delta","delta":"**Reading "}`, `{"type":"response.reasoning_summary_text.delta","delta":"both**\n\nTwo names."}`)
		select {
		case <-finish:
		case <-r.Context().Done():
			return
		}
		send(`{"type":"response.reasoning_summary_part.added","summary_index":1}`, `{"type":"response.reasoning_summary_text.delta","delta":"**Choosing**\n\nBy the file."}`,
			`{"type":"response.output_item.done","item":{"type":"reasoning","summary":[]}}`)
		testdir.WriteModelResponse(t, w, testdir.CallReply("read", "path", "chapters.txt"))
	}))
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Hello")
	c.waitReply(events, path, "Ready.")
	c.sendMessage(path, q)
	waitConsole(t, events, "the heading of the thinking", func() bool {
		now := c.view(path).Thinking
		return now != nil && now.Title == "Reading both"
	})
	close(finish)
	c.waitReply(events, path, "Harbor.")
	if now := c.view(path).Thinking; now != nil {
		t.Errorf("still thinking after the answer: %+v", now)
	}
	if got, want := c.thoughts(path), []string{"**Reading both**\n\nTwo names.\n\n**Choosing**\n\nBy the file."}; !slices.Equal(got, want) {
		t.Errorf("thinking %q, want %q", got, want)
	}
	items := c.view(path).Items
	work := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "tools" })
	if work < 0 || len(items[work].Calls) != 2 || items[work].Calls[0].Kind != "think" || items[work].Calls[1].Kind != "read" {
		t.Errorf("work of the turn: %+v", items)
	}
}
