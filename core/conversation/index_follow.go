package conversation

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/linediff"
)

// follow keeps what is staged of a file in step while a person takes back a change of it that Git did not compare: the file
// held now and will hold next. Where the change is staged too the next commit would bring it back, so it goes from there.
// What else is staged stays. The record tells what was there.
func (x projectIndex) follow(ctx context.Context, file string, now, next turnFile, record *undoFile) error {
	staged, err := x.entry(ctx, file)
	if errors.Is(err, errConflict) {
		return nil // Nothing of it is committed before the person settles it.
	}
	if err != nil {
		return err
	}
	last, err := x.committed(ctx, file)
	if err != nil || staged == last {
		return err
	}
	to, err := x.without(ctx, file, last, staged, now, next)
	if err != nil || to == staged {
		return err
	}
	if err := x.put(ctx, file, to); err != nil {
		return err
	}
	record.Staged, record.LeftStaged = &staged, to
	return nil
}

// leave takes files out of what is staged after a project was put back: those that this changed, and what nobody staged
// but looks so, because the commit moved that the index is compared with.
func (x projectIndex) leave(ctx context.Context, changed []ChangedFile, was stage) error {
	s, err := x.stage(ctx)
	if err != nil {
		return err
	}
	for name := range was.files {
		if !slices.ContainsFunc(changed, func(f ChangedFile) bool { return x.name(f.Path) == name }) {
			delete(s.files, name)
		}
	}
	var names bytes.Buffer
	for name := range s.files {
		names.WriteString(name + "\x00")
	}
	if names.Len() > 0 {
		_, err = x.git(ctx, &names, "reset", "--quiet", "--pathspec-from-file=-", "--pathspec-file-nul")
	}
	return err
}

// without is what is staged of a file when a change goes that took it from next to now. What the last commit has too is not
// staged and stays, or the next commit would take it back.
func (x projectIndex) without(ctx context.Context, file string, last, staged indexEntry, now, next turnFile) (indexEntry, error) {
	was, err := x.write(ctx, file, now)
	if err != nil {
		return staged, err
	}
	to, err := x.write(ctx, file, next)
	switch {
	case err != nil || now.Missing && !staged.holds(was):
		return staged, err
	case now.Missing || next.Missing:
		return last, nil
	case !staged.holds(to):
		to.Blob, err = x.withoutLines(ctx, last, staged, was, to)
		if errors.Is(err, errMixed) && staged.holds(was) {
			return last, nil // It has no lines to choose from.
		}
	}
	// Windows does not know whether a file may be run, but Git does.
	if gitMode(now.Mode) == gitMode(next.Mode) || staged.Mode == last.Mode {
		to.Mode = cmp.Or(staged.Mode, last.Mode)
	}
	return to, err
}

// committed reads a file of the last commit.
func (x projectIndex) committed(ctx context.Context, file string) (indexEntry, error) {
	last, err := lastCommit(ctx, x.top)
	if err != nil {
		return indexEntry{}, err
	}
	out, err := readProjectGit(ctx, x.top, nil, "--literal-pathspecs", "ls-tree", "-z", last, "--", x.name(file))
	head, _, _ := strings.Cut(string(out), "\t")
	parts := strings.Split(head, " ") // the mode, the kind and the id
	if err != nil || len(parts) != 3 || parts[1] != "blob" {
		return indexEntry{}, err
	}
	return indexEntry{parts[0], parts[2]}, nil
}

// write makes a blob of what a file holds, as staging it would.
func (x projectIndex) write(ctx context.Context, file string, f turnFile) (indexEntry, error) {
	if f.Missing {
		return indexEntry{}, nil
	}
	mode, data, args := gitMode(f.Mode), f.Data, []string{"hash-object", "-w", "--stdin", "--path=" + x.name(file)}
	if f.Link != "" {
		mode, data, args = linkMode, []byte(f.Link), args[:3]
	}
	blob, err := x.git(ctx, bytes.NewBuffer(data), args...)
	return indexEntry{mode, strings.TrimSpace(string(blob))}, err
}

// holds tells whether two entries hold the same, however the file may be used.
func (e indexEntry) holds(o indexEntry) bool {
	return e.Blob == o.Blob && (e.Mode == linkMode) == (o.Mode == linkMode)
}

// withoutLines makes a blob of the staged text without the lines that a change took from left to was, or refuses where these
// stand among others that are not staged.
func (x projectIndex) withoutLines(ctx context.Context, last, staged, was, left indexEntry) (string, error) {
	var texts [4][]byte
	for i, e := range []indexEntry{staged, was, left, last} {
		if e.Mode == linkMode {
			return "", errMixed
		}
		if e.Blob == "" {
			continue
		}
		var err error
		if texts[i], err = readProjectGit(ctx, x.top, nil, "cat-file", "blob", e.Blob); err != nil {
			return "", err
		}
		if linediff.Binary(texts[i]) {
			return "", errMixed
		}
	}
	var runs [3][]lineRun // by the lines of the staged text
	for i, text := range texts[1:] {
		lines, err := linediff.Lines(ctx, texts[0], text)
		if err != nil {
			return "", err
		}
		runs[i] = runsOf(lines, [][2]int{{0, len(lines)}}, '-')
	}
	take, err := takenOut(runs[0], runs[1], runs[2])
	if err != nil {
		return "", err
	}
	if len(take) == 0 {
		return staged.Blob, nil
	}
	blob, err := x.git(ctx, bytes.NewBufferString(replaced(slices.Collect(strings.Lines(string(texts[0]))), take)), "hash-object", "-w", "--stdin")
	return strings.TrimSpace(string(blob)), err
}

// takenOut gives the runs of the staged text that a change which goes stands in, the last first. The three lists tell what
// differs there from the file with the change, without it, and in the last commit.
func takenOut(toWas, toLeft, toLast []lineRun) (take []lineRun, err error) {
	for _, r := range slices.Backward(toLeft) {
		stood := slices.ContainsFunc(toWas, r.same) // The change is not there.
		staged := r.staged(toLast)
		// Lines that are not staged stood here too, and some of them went or came with the change.
		mixed := slices.ContainsFunc(toWas, func(o lineRun) bool { return touches([]lineRun{o}, r) && !slices.ContainsFunc(toLeft, o.same) })
		// With no staged line here, and none of the last commit that is staged to go, only those changed.
		apart := r.from == r.to && slices.ContainsFunc(toWas, func(o lineRun) bool { return o.from == r.from && o.to == r.to }) &&
			!slices.ContainsFunc(toLast, func(o lineRun) bool { return len(o.lines) > 0 && touches([]lineRun{o}, r) })
		switch {
		case stood || len(staged) == 0 || mixed && apart:
		case mixed:
			return nil, errMixed
		default:
			take = append(take, staged...)
		}
	}
	return take, nil
}

// staged gives the parts of a run of the staged text that the last commit has not, the last first.
func (r lineRun) staged(toLast []lineRun) (parts []lineRun) {
	for _, o := range slices.Backward(toLast) {
		if !r.meets(o) {
			continue
		}
		if r.from >= o.from && r.to <= o.to {
			return []lineRun{r}
		}
		part := lineRun{from: max(r.from, o.from), to: min(r.to, o.to)}
		for _, line := range o.lines {
			if slices.Contains(r.lines, line) {
				part.lines = append(part.lines, line)
			}
		}
		if part.from < part.to || len(part.lines) > 0 {
			parts = append(parts, part)
		}
	}
	return parts
}

// meets tells whether two runs have a line in common, or stand at the same place where one of them has none.
func (r lineRun) meets(o lineRun) bool {
	if r.from == r.to || o.from == o.to {
		return touches([]lineRun{r}, o)
	}
	return r.from < o.to && o.from < r.to
}
