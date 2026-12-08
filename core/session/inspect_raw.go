package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"iter"
	"os"
	"unicode/utf8"
)

// A live transcript may end in a partially written record.
func transcriptLines(ctx context.Context, path string) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		f, err := os.Open(path)
		if err != nil {
			yield(nil, err)
			return
		}
		defer f.Close()
		r := bufio.NewReader(f)
		for {
			if err := ctx.Err(); err != nil {
				yield(nil, err)
				return
			}
			line, err := r.ReadBytes('\n')
			if errors.Is(err, io.EOF) {
				if json.Valid(line) {
					yield(line, nil)
				}
				return
			}
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(line, nil) {
				return
			}
		}
	}
}

type RawItem struct {
	ID        int    `json:"id"`
	Source    string `json:"source"`
	Item      any    `json:"item"`
	Truncated bool   `json:"truncated"`
	Bytes     int    `json:"bytes,omitzero"`
}

func rawItem(row entry[json.RawMessage]) RawItem {
	v := RawItem{ID: row.ID, Source: row.Source, Item: row.Item}
	const limit = 256 << 10
	if len(row.Item) > limit {
		n := limit
		for !utf8.RuneStart(row.Item[n]) {
			n--
		}
		v.Item, v.Truncated = string(row.Item[:n]), true
	}
	return v
}

func ReadEntry(ctx context.Context, path string, id int) (RawItem, error) {
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return RawItem{}, err
		}
		var row entry[json.RawMessage]
		if err := json.Unmarshal(line, &row); err != nil {
			return RawItem{}, err
		}
		if row.ID == id && row.Item != nil {
			return rawItem(row), nil
		}
		if row.ID >= id {
			break
		}
	}
	return RawItem{}, fs.ErrNotExist
}

func ReadHead(ctx context.Context, path string) ([]RawItem, error) {
	head := []RawItem{}
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return nil, err
		}
		var row entry[json.RawMessage]
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, err
		}
		switch row.Source {
		case "instructions", "tool", "head", "task_brief":
			item := rawItem(row)
			item.Bytes = len(row.Item)
			head = append(head, item)
		default:
			return head, nil
		}
	}
	return head, nil
}
