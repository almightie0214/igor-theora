package session

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// changeLimit caps what one side of a comparison reads.
const changeLimit = 2 << 20

// watchChange reads a file the assistant is about to write. What it returns compares the file afterwards.
// Only a conversation shows these lines, so a Task's sessions read nothing.
func (s *conversation) watchChange(tool, path string) func(context.Context) *linediff.Change {
	none := func(context.Context) *linediff.Change { return nil }
	if s.Role != "assistant" || tool != "write" && tool != "edit" {
		return none
	}
	path = s.inWorkDir(path)
	before, ok := changeSide(path)
	if !ok {
		return none
	}
	return func(ctx context.Context) *linediff.Change {
		after, ok := changeSide(path)
		if !ok {
			return nil
		}
		change, err := linediff.Diff(ctx, before, after, true)
		if err != nil {
			return nil
		}
		return &change
	}
}

// plannedChange is what a call of a file tool would do to its file, for the person who is asked to allow it.
// It is nil when that cannot be told: the tool then says why, once it is allowed.
func (s *conversation) plannedChange(ctx context.Context, call codex.Item) *linediff.Change {
	a, err := s.builtinArgs(call)
	if err != nil {
		return nil
	}
	path := a.text["path"]
	before, ok := changeSide(s.inWorkDir(path))
	if !ok {
		return nil
	}
	after := []byte(a.text["content"])
	if call.Name == "edit" {
		edits, err := s.resolveEdits(path, a)
		if err != nil {
			return nil
		}
		if after, err = sandbox.Edited(path, before, edits); err != nil {
			return nil
		}
	}
	change, err := linediff.Diff(ctx, before, after, true)
	if err != nil {
		return nil
	}
	return &change
}

func (s *conversation) inWorkDir(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(s.WorkDir, path)
}

// changeSide reads one side: a missing file is empty, and one that is too large or no text has no lines to show.
func changeSide(path string) ([]byte, bool) {
	f, _, err := fileio.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, changeLimit+1))
	return data, err == nil && len(data) <= changeLimit && !linediff.Binary(data)
}
