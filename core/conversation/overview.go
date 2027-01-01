package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Made is something a conversation brought into being: a new file, a drawing in its words, or a frame of its canvas.
type Made struct {
	Kind string    `json:"kind"` // file, visual or canvas
	Name string    `json:"name"` // the path of a file
	ID   int64     `json:"id,omitzero"`
	At   time.Time `json:"at"`
}

// Overview is what the panel lists of a conversation besides what its view already tells, the newest first.
type Overview struct {
	Made  []Made   `json:"made"`
	Pages []string `json:"pages"` // of the web, that a model read
	// Servers are the addresses of this computer that what runs in the conversation printed.
	Servers []string `json:"servers"`
}

// The most of each that a person is shown.
const (
	madeLimit  = 200
	pagesLimit = 8
)

// Overview reads what the conversation made and read. Nothing of it is kept.
func (e *Engine) Overview(ctx context.Context, id string) (Overview, error) {
	out := Overview{Made: []Made{}, Pages: []string{}, Servers: e.servers(id)}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return out, err
	}
	calls, err := e.Store.DrawnAndRead(id)
	if err != nil {
		return out, err
	}
	for _, row := range calls {
		var step Step
		if err := json.Unmarshal(row.Data, &step); err != nil {
			return out, err
		}
		if step.Visual != "" {
			at, _ := time.Parse(time.RFC3339, row.RecordedAt)
			out.Made = append(out.Made, Made{Kind: "visual", Name: step.Visual, ID: row.ID, At: at})
			continue
		}
		if step.Status != "" {
			continue // It was not let through, or read nothing.
		}
		for _, page := range append(step.Pages, step.Target) {
			if strings.HasPrefix(page, "http") && len(out.Pages) < pagesLimit && !slices.Contains(out.Pages, page) {
				out.Pages = append(out.Pages, page)
			}
		}
	}
	files, err := e.newFiles(ctx, c)
	if err != nil {
		return out, err
	}
	frames, err := framesMade(c.Dir)
	if err != nil {
		return out, err
	}
	out.Made = append(append(out.Made, files...), frames...)
	slices.SortStableFunc(out.Made, func(a, b Made) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.Name, b.Name)) })
	out.Made = out.Made[:min(len(out.Made), madeLimit)]
	return out, nil
}

// newFiles are the files that were not there when the conversation began and are now.
func (e *Engine) newFiles(ctx context.Context, c store.Conversation) ([]Made, error) {
	list, err := backups(c.Dir)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	cmpr, err := e.compare(ctx, c, list, 0, len(list), "", false)
	if err != nil {
		return nil, err
	}
	start, end, err := cmpr.states()
	if err != nil {
		return nil, err
	}
	var made []Made
	for p, s := range end {
		if s.missing || !start[p].missing {
			continue
		}
		info, err := os.Lstat(diskPath(c.Folder, p))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		made = append(made, Made{Kind: "file", Name: p, At: info.ModTime()})
	}
	return made, nil
}

func framesMade(dir string) ([]Made, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	b, err := readBoard(root)
	made := make([]Made, 0, len(b.Frames))
	for _, f := range b.Frames {
		m := Made{Kind: "canvas", Name: f.Name}
		// A frame whose file is gone is still on the canvas, which says so.
		if info, err := os.Stat(filepath.Join(dir, canvasDir, f.File)); err == nil {
			m.At = info.ModTime()
		}
		made = append(made, m)
	}
	return made, err
}
