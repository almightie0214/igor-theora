package conversation

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// userMemory and projectMemory name the two memories, as a step tells which one it wrote.
const userMemory, projectMemory = "user", "project"

func userMemoryPath(home string) string { return filepath.Join(home, "memory", "user.md") }

// projectMemoryPath takes the folder that Theora keeps of the project.
func projectMemoryPath(dir string) string { return filepath.Join(dir, "memory.md") }

// Guide is a text that every new conversation takes in whole: a memory, or a file of instructions in the project.
type Guide struct {
	Name string    `json:"name"` // user, project, AGENTS.md or CLAUDE.md
	Path string    `json:"path"`
	Text string    `json:"text"`
	At   time.Time `json:"at,omitzero"` // when it was written, absent while there is none
	// Hash tells the text apart from what is written after it was read.
	Hash string `json:"hash"`
	// Barred: a permission rule keeps it out of conversations.
	Barred bool `json:"barred,omitempty"`
}

// ErrGuideChanged means that a memory holds other words than those the person changed.
var ErrGuideChanged = lang.Errorf("그사이 바뀌었습니다")

// Guides reads what the new conversations of a project take in, or of any project when it is empty.
func (e *Engine) Guides(repo string) ([]Guide, error) {
	guides := []Guide{{Name: userMemory, Path: userMemoryPath(e.Home)}}
	if repo != "" {
		path, err := e.memoryPath(repo)
		if err != nil {
			return nil, err
		}
		guides = append(guides, Guide{Name: projectMemory, Path: path})
		for _, name := range contractNames {
			guides = append(guides, Guide{Name: name, Path: filepath.Join(repo, name)})
		}
	}
	e.settings.Lock()
	rules, err := e.loadRules()
	e.settings.Unlock()
	if err != nil {
		return nil, err
	}
	for i := range guides {
		g := &guides[i]
		if err := g.read(); err != nil {
			return nil, err
		}
		g.Barred = rules.Decide(permission.At(repo), "default", "read", g.Path).Effect != "allow"
	}
	return guides, nil
}

func (e *Engine) memoryPath(repo string) (string, error) {
	if repo == "" {
		return userMemoryPath(e.Home), nil
	}
	repo, err := existingFolder(repo)
	if err != nil {
		return "", err
	}
	key, err := taskloop.ProjectKey(repo)
	return projectMemoryPath(filepath.Join(e.Home, "projects", key)), err
}

func (g *Guide) read() error {
	info, err := os.Stat(g.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var data []byte
	if err == nil {
		if data, err = fileio.ReadFile(g.Path); err != nil {
			return err
		}
		if !utf8.Valid(data) {
			return lang.Errorf("UTF-8 글이 아님: %s", g.Path)
		}
		g.At = info.ModTime()
	}
	hash := sha256.Sum256(data)
	g.Text, g.Hash = string(data), hex.EncodeToString(hash[:])
	return nil
}

// SaveMemory writes the person's memory, or that of a project, over the text with the hash. The assistant writes it too, so
// another text stays.
func (e *Engine) SaveMemory(repo, text, hash string) (Guide, error) {
	g := Guide{Name: userMemory}
	if repo != "" {
		g.Name = projectMemory
	}
	var err error
	if g.Path, err = e.memoryPath(repo); err != nil {
		return g, err
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	if err := g.read(); err != nil {
		return g, err
	}
	if g.Hash != hash {
		return g, ErrGuideChanged
	}
	if err := os.MkdirAll(filepath.Dir(g.Path), 0700); err != nil {
		return g, err
	}
	if err := fileio.WriteFile(g.Path, []byte(text), 0600); err != nil {
		return g, err
	}
	return g, g.read()
}

// memoryAt names the memory that a path is for a conversation, empty for any other file.
func (e *Engine) memoryAt(c store.Conversation, path string) string {
	switch fileio.NormalizedPath(path) {
	case fileio.NormalizedPath(userMemoryPath(e.Home)):
		return userMemory
	case fileio.NormalizedPath(projectMemoryPath(filepath.Dir(filepath.Dir(c.Dir)))):
		return projectMemory
	}
	return ""
}

// remembers names the memory that a step wrote, or the folder of skills/ it wrote in, for the line under the answer.
func (e *Engine) remembers(c store.Conversation, s Step) string {
	if s.Kind != "edit" || s.Status != "" || s.Target == "" {
		return ""
	}
	path := s.Target
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.Folder, path)
	}
	if name := e.memoryAt(c, path); name != "" {
		return name
	}
	inside, err := filepath.Rel(config.SkillKind.Dir(e.Home), path)
	if name, _, ok := strings.Cut(inside, string(filepath.Separator)); err == nil && ok && filepath.IsLocal(inside) {
		return "skill/" + name
	}
	return ""
}
