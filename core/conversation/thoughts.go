package conversation

import (
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// thoughts follows the thinking of one model request. A summary waits until the answer it led to is kept: an
// attempt that failed leaves none. One that came after words of the answer waits for those too.
type thoughts struct {
	wanted      bool
	since       time.Time
	line        string // the summary's last line so far
	done, later []Step
}

// Models put a heading over each part of a summary.
var thoughtHeading = regexp.MustCompile(`^\s*\*\*([^*]+)\*\*\s*$`)

func (l *live) thought(t codex.Thought) {
	l.mu.Lock()
	changed := l.progress.Thinking == nil || t.Done
	if t.Done {
		if text := strings.TrimSpace(t.Text); text != "" && l.thoughts.wanted {
			list := &l.thoughts.done
			if len(l.stream) > 0 {
				list = &l.thoughts.later
			}
			*list = append(*list, Step{Kind: "think", Name: "think", Start: l.thoughts.since, End: time.Now().UTC(), Text: text})
		}
		l.progress.Thinking, l.thoughts.line = nil, ""
	} else {
		if l.progress.Thinking == nil {
			l.progress.Thinking, l.thoughts.since = &Thinking{}, time.Now().UTC()
		}
		lines := strings.Split(l.thoughts.line+t.Text, "\n")
		l.thoughts.line = lines[len(lines)-1]
		for _, line := range lines {
			if m := thoughtHeading.FindStringSubmatch(line); m != nil && m[1] != l.progress.Thinking.Title {
				l.progress.Thinking = &Thinking{Title: store.Line(m[1], 120)}
				changed = true
			}
		}
	}
	l.mu.Unlock()
	if changed {
		l.progressChanged()
	}
}

// forget drops what an answer that never came was thought from. Callers hold l.mu.
func (l *live) forget() {
	l.progress.Thinking, l.thoughts = nil, thoughts{wanted: l.thoughts.wanted}
}

// keepThoughts puts the summaries ahead of what they led to. Those that came after words follow once the words are kept.
func (l *live) keepThoughts() error {
	l.mu.Lock()
	done := l.thoughts.done
	l.thoughts.done = nil
	if len(l.stream) == 0 {
		done, l.thoughts.later = append(done, l.thoughts.later...), nil
	}
	l.mu.Unlock()
	for _, t := range done {
		if err := l.Store.ConversationEvent(l.c.ID, "tool", "turn", t.Name, t); err != nil {
			return err
		}
	}
	return nil
}
