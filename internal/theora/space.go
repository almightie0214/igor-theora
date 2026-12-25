package theora

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// bigItem is a conversation or Task that takes much room.
type bigItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Repo  string `json:"repo"` // empty for a conversation without a project
	Size  int64  `json:"size"`
	// Worktree tells of the folder that a conversation has for itself.
	Worktree *spaceWorktree `json:"worktree,omitempty"`
}

type spaceWorktree struct {
	conversation.Unsaved
	At string `json:"at"` // when the conversation last went on
	// Stays says why it cannot be cleared now.
	Stays string `json:"stays,omitempty"`
}

// room adds up what folders take. It ends when the person looks elsewhere.
type room struct {
	ctx  context.Context
	Size int64 `json:"size"`
	// Shared is the part of Size that belongs to no item: the snapshots of all Tasks of a project lie together.
	Shared int64     `json:"shared,omitempty"`
	Items  []bigItem `json:"items,omitempty"`
	// Unread counts the folders and files that could not be looked at.
	Unread int `json:"unread,omitempty"`
}

var taskRun = regexp.MustCompile(`^(T-[1-9][0-9]*)-`)

// space measures one part of what Theora keeps. Nothing of it is saved: it would be wrong right after.
func (a *consoleAPI) space(r *http.Request) (any, error) {
	m := &room{ctx: r.Context()}
	projects := filepath.Join(a.home, "projects")
	sizes := map[string]int64{}
	switch part := r.PathValue("part"); part {
	case "chats":
		for _, project := range m.folders(projects) {
			for _, dir := range m.folders(filepath.Join(project, "conversations")) {
				sizes[filepath.Base(dir)] += m.add(dir, filepath.Join(dir, "turns.git"))
			}
		}
		if err := m.playgrounds(a, sizes); err != nil {
			return nil, err
		}
	case "tasks":
		if err := m.tasks(a, projects, sizes); err != nil {
			return nil, err
		}
	case "worktrees":
		return m, m.worktrees(a)
	case "turns":
		for _, project := range m.folders(projects) {
			for _, dir := range m.folders(filepath.Join(project, "conversations")) {
				m.add(filepath.Join(dir, "turns.git"))
			}
		}
	case "archive":
		m.add(filepath.Join(a.home, "archive"))
	case "rest":
		m.add(a.home, projects, filepath.Join(a.home, "archive"), filepath.Join(a.home, "theora-work"))
		for _, project := range m.folders(projects) {
			m.add(project, filepath.Join(project, "conversations"), filepath.Join(project, "runs"), filepath.Join(project, "internal.git"))
		}
	default:
		return nil, &apiError{http.StatusNotFound, lang.Errorf("모르는 자료: %s", part)}
	}
	if err := m.ctx.Err(); err != nil {
		return nil, err
	}
	return m, m.name(a, sizes)
}

// playgrounds are the folders of conversations without a project.
func (m *room) playgrounds(a *consoleAPI, sizes map[string]int64) error {
	items, err := a.db.RetentionItems()
	if err != nil {
		return err
	}
	owner := map[string]string{}
	for _, item := range items {
		owner[fileio.NormalizedPath(item.Repo)] = item.ID
	}
	for _, dir := range m.folders(config.PlaygroundDir(a.profile)) {
		sizes[owner[fileio.NormalizedPath(dir)]] += m.add(dir)
	}
	return nil
}

// worktrees are the folders that conversations have for themselves, outside of what Theora keeps.
func (m *room) worktrees(a *consoleAPI) error {
	list, err := a.db.Conversations()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, c := range list {
		if w := c.Worktree; w != nil && !c.Archived && w.State == store.WorktreeMade && !seen[c.Folder] {
			seen[c.Folder] = true
			m.Items = append(m.Items, bigItem{ID: c.ID, Title: c.Title, Repo: c.Project, Size: m.add(w.Folder), Worktree: &spaceWorktree{At: c.ActiveAt}})
		}
	}
	cleared, err := a.db.ClearedWorktrees()
	for _, w := range cleared {
		m.add(w.Trash)
	}
	m.largest()
	for i := range m.Items {
		w := m.Items[i].Worktree
		for _, c := range list {
			if c.ID == m.Items[i].ID && m.ctx.Err() == nil {
				var stays error
				w.Unsaved, stays = a.conversations.Unsaved(m.ctx, c.Worktree.Folder)
				if stays = cmp.Or(a.conversations.MayClear(m.ctx, *c.Worktree), stays); stays != nil {
					w.Stays = a.language().Error(stays)
				}
			}
		}
	}
	return cmp.Or(err, m.ctx.Err())
}

func (m *room) tasks(a *consoleAPI, projects string, sizes map[string]int64) error {
	runs, err := a.db.RunFolders()
	if err != nil {
		return err
	}
	for _, project := range m.folders(projects) {
		m.Shared += m.add(filepath.Join(project, "internal.git"))
		for _, dir := range m.folders(filepath.Join(project, "runs")) {
			if id := taskRun.FindStringSubmatch(filepath.Base(dir)); id != nil {
				sizes[id[1]] += m.add(dir)
			}
		}
	}
	for _, dir := range m.folders(filepath.Join(a.home, "theora-work")) {
		size, id := m.add(dir), ""
		for _, run := range runs {
			if run.Workspace == filepath.Base(dir) {
				id = run.ID
			}
		}
		sizes[id] += size
	}
	return nil
}

func (m *room) folders(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.Unread++
	}
	var found []string
	for _, e := range entries {
		if e.IsDir() {
			found = append(found, filepath.Join(dir, e.Name()))
		}
	}
	return found
}

// add counts the files below dir but for those in the folders left out. One that goes meanwhile takes no room.
func (m *room) add(dir string, leftOut ...string) (size int64) {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if m.ctx.Err() != nil {
			return filepath.SkipAll
		}
		var info fs.FileInfo
		if err == nil && !d.IsDir() {
			info, err = d.Info()
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			m.Unread++
		case d.IsDir() && slices.Contains(leftOut, path):
			return filepath.SkipDir
		case info != nil:
			size += info.Size()
		}
		return nil
	})
	m.Size += size
	return size
}

// name gives the twenty largest that are not archived.
func (m *room) name(a *consoleAPI, sizes map[string]int64) error {
	if len(sizes) == 0 {
		return nil
	}
	items, err := a.db.RetentionItems()
	if err != nil {
		return err
	}
	for _, item := range items {
		if size := sizes[item.ID]; size > 0 && item.ArchivedAt == "" {
			if config.IsPlayground(a.profile, item.Repo) {
				item.Repo = ""
			}
			m.Items = append(m.Items, bigItem{ID: item.ID, Title: item.Title, Repo: item.Repo, Size: size})
		}
	}
	m.largest()
	return nil
}

func (m *room) largest() {
	slices.SortFunc(m.Items, func(a, b bigItem) int { return cmp.Compare(b.Size, a.Size) })
	m.Items = m.Items[:min(20, len(m.Items))]
}
