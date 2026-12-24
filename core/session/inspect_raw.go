package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"os"
)

// A live transcript may end in a partially written record.
func transcriptLines(ctx context.Context, path string) iter.Seq2[[]byte, error] {
	return linesFrom(ctx, path, 0)
}

// linesFrom begins at a byte offset, where a record must begin.
func linesFrom(ctx context.Context, path string, from int64) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		f, err := os.Open(path)
		if err != nil {
			yield(nil, err)
			return
		}
		defer f.Close()
		if _, err := f.Seek(from, io.SeekStart); err != nil {
			yield(nil, err)
			return
		}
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
