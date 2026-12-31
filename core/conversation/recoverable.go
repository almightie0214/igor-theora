package conversation

import (
	"bytes"
	"context"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// recoverable tells whether what a file outside the project holds now can be had again after a write: the last commit of
// its repository has it, or this conversation wrote it over something that could be had again. The backup of a turn does
// not hold such a file. What cannot be made sure of cannot be had again.
func (l *live) recoverable(ctx context.Context, path string) bool {
	now, err := diskState(path)
	if err != nil {
		return false
	}
	if l.wroteAs(path, now) {
		return true
	}
	if !now.held || now.mode == linkMode {
		return false
	}
	index, err := openIndex(filepath.Dir(path))
	if err != nil {
		return false
	}
	last, err := index.committed(ctx, filepath.Base(path))
	if err != nil || last.Blob == "" {
		return false
	}
	// Git may have checked it out with other line ends than it keeps.
	if last.Blob != now.id && last.Blob != blobID(bytes.ReplaceAll(now.data, []byte("\r\n"), []byte("\n"))) {
		return false
	}
	l.noteRecoverable(path, now)
	return true
}

func (l *live) wroteAs(path string, now state) bool {
	id, ok := l.recovers[fileio.NormalizedPath(path)]
	return ok && !now.missing && id == now.id
}

func (l *live) noteRecoverable(path string, now state) {
	if l.recovers == nil {
		l.recovers = map[string]string{}
	}
	l.recovers[fileio.NormalizedPath(path)] = now.id
}

// remembering has a write outside the project keep what recoverable knows of the file.
func (l *live) remembering(write func(string) error) func(string) error {
	return func(path string) error {
		dest, err := turnFilePath(l.c.Folder, path)
		if err != nil || inside(l.c.Folder, dest) {
			return write(path)
		}
		before, unknown := diskState(dest)
		known := unknown == nil && (before.missing || l.wroteAs(dest, before))
		if err := write(path); err != nil || !known {
			return err
		}
		if after, err := diskState(dest); err == nil && !after.missing {
			l.noteRecoverable(dest, after)
		}
		return nil
	}
}
