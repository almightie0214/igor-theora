package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Rewind goes back to an earlier point of the conversation. Rows are never taken out of a transcript: a row says after
// which one the conversation goes on, and those between are off its path.
type Rewind struct {
	Word  int    // the person's words it goes back to, or 0 for the first that the transcript has
	Again bool   // the model answers them again; without it the conversation goes on before them
	Text  string // what the model hears of it
}

// rewound is what the transcript keeps of a Rewind.
type rewound struct {
	Back  int  `json:"back"` // the last row still on the path
	Again bool `json:"again,omitzero"`
}

// gap is the rows between two that follow each other on the path.
type gap struct{ after, before int }

// trail tells the rows a conversation still goes by from those it went back over.
type trail struct {
	gaps []gap // the last first
	next int   // the row after the last
	back int   // where the Rewind the transcript has no row of yet goes
}

func (t trail) passed(id int) bool {
	return slices.ContainsFunc(t.gaps, func(g gap) bool { return g.after < id && id < g.before })
}

// from is the last row that stays, given that of the words.
func (w Rewind) from(row int) int {
	if w.Again {
		return row
	}
	return row - 1
}

// rowSource reads what a row is without the rest of it: a request can take megabytes.
func rowSource(line []byte) string {
	const key = `"source":"`
	head := line[:min(len(line), 120)] // The time and the number come before it.
	_, rest, _ := bytes.Cut(head, []byte(key))
	source, _, _ := bytes.Cut(rest, []byte{'"'})
	return string(source)
}

// readTrail walks back from the end, and with a Rewind the transcript has no row of yet from there.
func readTrail(ctx context.Context, path string, pending *Rewind) (t trail, err error) {
	var turns []gap
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return t, err
		}
		t.next++
		source := rowSource(line)
		if source != "rewind" && (source != "human" || pending == nil) {
			continue
		}
		var row entry[json.RawMessage]
		if err := json.Unmarshal(line, &row); err != nil {
			return t, err
		}
		switch {
		case row.Rewind != nil:
			turns = append(turns, gap{row.Rewind.Back, row.ID})
		case row.Seq == pending.Word || pending.Word == 0 && t.back == 0:
			t.back = pending.from(row.ID)
		}
	}
	t.next++
	if pending != nil {
		if t.back == 0 { // The process stopped before it wrote the words down, so nothing follows them.
			t.back = t.next - 1
		}
		turns = append(turns, gap{t.back, t.next})
	}
	at := t.next
	for _, g := range slices.Backward(turns) {
		if g.before <= at {
			t.gaps, at = append(t.gaps, g), g.after
		}
	}
	return t, nil
}

// rewind writes the row of the Rewind this session begins with, and goes on from it.
func (r *replay) rewind() error {
	if err := r.log.keepHistory(); err != nil {
		return err
	}
	item := message(r.Rewind.Text)
	id := r.log.writeEntry(entry[any]{Source: "rewind", Item: item, Rewind: &rewound{r.log.trail.back, r.Rewind.Again}})
	if r.log.err != nil {
		return r.log.err
	}
	r.turnBack(id, item, r.Rewind.Again)
	r.record(Event{Rewound: true})
	return nil
}

// turnBack leaves the conversation waiting for the person, or for the model to answer them again. A CLI keeps its own
// record of the conversation, which holds what the person went back over, so it starts anew.
func (r *replay) turnBack(id int, item codex.Item, again bool) {
	r.external, r.waiting = "", !again
	r.appendTail(id, item, "")
}

// keepHistory copies a history that loses sections, those of compactions the person went back over, under the number of
// the row that goes back.
func (t *transcript) keepHistory() (err error) {
	from, err := t.openHistory(os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer from.Close()
	if info, err := from.Stat(); err != nil || info.Size() <= t.historyEnd {
		return err
	}
	to, err := os.OpenFile(keptHistory(t.file.Name(), len(t.ends)), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, to.Close()) }()
	if _, err := io.Copy(to, from); err != nil {
		return err
	}
	return to.Sync()
}

func keptHistory(path string, row int) string {
	return strings.TrimSuffix(historyPath(path), ".md") + "." + strconv.Itoa(row) + ".md"
}
