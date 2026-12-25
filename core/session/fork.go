package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Part is the first part of a transcript that another conversation goes on from.
type Part struct {
	Heard []int // the words of the person that the model goes by
	Last  int   // the highest number of a word in it, also of those the person went back over
	moved map[int64]int64
	// historyEnd is how much of the history it refers to.
	historyEnd int64
}

// At is where the row begins now that began at an offset of the whole transcript.
func (p Part) At(offset int64) (int64, bool) {
	at, ok := p.moved[offset]
	return at, ok
}

// Until is where a fork leaves the other conversation.
type Until struct {
	Answer int64     // the offset of the row of an answer, or 0 to go on from as much as can be
	Began  time.Time // when the turn at work did, if any: what came of its last request is not whole yet
}

func (u Until) row(ctx context.Context, path string) (last int, err error) {
	if u.Answer != 0 {
		row, err := readRowAt(ctx, path, u.Answer)
		return row.ID, err
	}
	var asked []byte
	before := 0
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return 0, err
		}
		if rowSource(line) == "model_request" && !bytes.HasSuffix(bytes.TrimSpace(line), []byte(`"memo":true}`)) {
			asked, before = line[:min(len(line), 120)], last
		}
		last++
	}
	if u.Began.IsZero() || asked == nil {
		return last, nil
	}
	_, rest, _ := bytes.Cut(asked, []byte(`"at":"`))
	at, _, _ := bytes.Cut(rest, []byte{'"'})
	when, err := time.Parse(time.RFC3339Nano, string(at))
	if err != nil {
		return 0, fmt.Errorf("transcript line %d: %w", before+1, err)
	}
	if when.Before(u.Began) { // The turn has asked the model nothing yet.
		return last, nil
	}
	return before, nil
}

// Fork begins the transcript at to with the first part of the one at from. The model hears text next. The requests stay
// out: nothing reads them to go on, and they are nearly all of the file.
func Fork(ctx context.Context, from, to string, until Until, text string) (p Part, err error) {
	last, err := until.row(ctx, from)
	if err != nil {
		return p, err
	}
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return p, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	out := bufio.NewWriter(f)
	rows, err := p.copyRows(ctx, from, last, out)
	if err != nil {
		return p, err
	}
	line, err := json.Marshal(entry[codex.Item]{At: time.Now().UTC().Format(time.RFC3339Nano), ID: rows + 1, Source: "fork", Item: message(text)})
	if err != nil {
		return p, err
	}
	_, err = out.Write(append(line, '\n'))
	if err = errors.Join(err, out.Flush(), f.Sync()); err != nil {
		return p, err
	}
	if err := p.follow(ctx, to); err != nil {
		return p, err
	}
	return p, copyHistory(from, to, last, p.historyEnd)
}

// copyRows writes the rows up to the one numbered last, and tells how many. The size of the model's window follows its answer.
func (p *Part) copyRows(ctx context.Context, from string, last int, out io.Writer) (rows int, err error) {
	p.moved = make(map[int64]int64)
	var was, now int64
	for line, err := range transcriptLines(ctx, from) {
		if err != nil {
			return rows, err
		}
		if rows >= last && rowSource(line) != "window" {
			break
		}
		rows++
		p.moved[was] = now
		was += int64(len(line))
		if line, err = forkRow(line, last-rows); err != nil {
			return rows, fmt.Errorf("transcript line %d: %w", rows, err)
		}
		if _, err := out.Write(line); err != nil {
			return rows, err
		}
		now += int64(len(line))
	}
	return rows, nil
}

// forkRow is a row as the fork keeps it, with so many more to come.
func forkRow(line []byte, more int) ([]byte, error) {
	source := rowSource(line)
	if source != "model_request" && source != "model_response" {
		return line, nil
	}
	var row transcriptRow
	if err := json.Unmarshal(line, &row); err != nil {
		return nil, err
	}
	if source == "model_request" {
		row.Exchange = nil
	} else {
		var resp codex.Response
		if row.Memo || row.Error != "" {
			return line, nil
		}
		if err := json.Unmarshal(row.Exchange, &resp); err != nil || len(resp.Items) <= more {
			return line, err
		}
		// What the model said after the answer does not come, so it is not to be missed either.
		resp.Items = resp.Items[:more]
		var err error
		if row.Exchange, err = json.Marshal(resp); err != nil {
			return nil, err
		}
	}
	line, err := json.Marshal(row)
	return append(line, '\n'), err
}

// follow reads which words and which history the rows on the path of the fork refer to.
func (p *Part) follow(ctx context.Context, path string) error {
	way, err := readTrail(ctx, path, nil)
	if err != nil {
		return err
	}
	id := 0
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return err
		}
		id++
		source := rowSource(line)
		if source != "human" && source != "memory" {
			continue
		}
		var row entry[json.RawMessage]
		if err := json.Unmarshal(line, &row); err != nil {
			return err
		}
		p.Last = max(p.Last, row.Seq)
		switch {
		case way.passed(id):
		case source == "human":
			p.Heard = append(p.Heard, row.Seq)
		case row.Segment != nil:
			p.historyEnd = row.Segment.HistoryEnd
		}
	}
	return nil
}

// copyHistory copies what a fork refers to. Of a history that lost sections since, what it was is kept under the number
// of the row that went back first after the fork.
func copyHistory(from, to string, last int, size int64) (err error) {
	if size == 0 {
		return nil
	}
	path := historyPath(from)
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	first, head := 0, strings.TrimSuffix(filepath.Base(path), ".md")+"."
	for _, file := range files {
		number, ok := strings.CutPrefix(strings.TrimSuffix(file.Name(), ".md"), head)
		if row, err := strconv.Atoi(number); ok && err == nil && row > last && (first == 0 || row < first) {
			first = row
		}
	}
	if first != 0 {
		path = keptHistory(from, first)
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(historyPath(to), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err := io.CopyN(out, in, size); err != nil {
		return err
	}
	return out.Sync()
}
