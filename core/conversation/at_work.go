package conversation

import (
	"cmp"

	"github.com/almightie0214/igor-theora/core/store"
)

// Work is one thing that is cut when the console ends.
type Work struct {
	// Kind is task, turn, ask for a turn that waits for the person's answer, command for one in the background, or shell for
	// what the person runs in a terminal.
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Line  string `json:"line,omitempty"`
}

// AtWork lists what the end of the console would cut now.
func (e *Engine) AtWork() ([]Work, error) {
	conversations, tasks, err := e.Store.Attended(nil)
	if err != nil {
		return nil, err
	}
	list, language := []Work{}, e.language()
	for _, t := range tasks {
		if a := taskAttention(language, t); a.State == "work" {
			list = append(list, Work{"task", t.ID + " " + t.Title, a.Line})
		}
	}
	for _, c := range conversations {
		title := cmp.Or(c.Title, c.ID)
		if a := e.conversationAttention(language, c, nil); a.Ask != "" {
			list = append(list, Work{"ask", title, a.Line})
		} else if a.State == "work" {
			list = append(list, Work{"turn", title, a.Line})
		}
		for _, j := range e.Background(c.ID) {
			if j.EndedAt.IsZero() {
				list = append(list, Work{"command", title, store.Line(j.Command, 300)})
			}
		}
		for _, t := range e.Terminals(c.ID) {
			if running := t.busy(); running != "" {
				list = append(list, Work{"shell", title, running})
			}
		}
	}
	return list, nil
}
