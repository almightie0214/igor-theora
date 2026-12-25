package theora

import (
	"cmp"
	"crypto/rand"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

// looked tells what a skill or plugin has in it before the person installs it.
type looked struct {
	ID          string          `json:"id"` // It waits under this for the person to install it or to close the window.
	Kind        config.ItemKind `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Skills      []string        `json:"skills,omitempty"`
	Rules       []string        `json:"rules,omitempty"`
	StartHooks  []string        `json:"start_hooks,omitempty"`
	Unused      []string        `json:"unused,omitempty"`
	Skipped     []string        `json:"skipped,omitempty"`
	Taken       string          `json:"taken,omitempty"` // the installed one that has the name
	Error       string          `json:"error,omitempty"` // what of it cannot be used
}

// lookAtSkill fetches a source and reads it. Nothing is installed.
func (a *consoleAPI) lookAtSkill(r *http.Request) (any, error) {
	var from skillSource
	if err := decode(r, &from, 1<<16); err != nil {
		return nil, err
	}
	id := rand.Text()
	stage, err := a.stage(id)
	if err != nil {
		return nil, err
	}
	seen := looked{ID: id}
	seen.Skipped, err = a.fetch(r.Context(), stage, from)
	if err == nil {
		err = a.describe(stage, &seen)
	}
	if err = cmp.Or(err, r.Context().Err()); err != nil { // The window may have gone meanwhile.
		return nil, errors.Join(err, dropStage(stage))
	}
	return seen, nil
}

func (a *consoleAPI) describe(stage string, seen *looked) error {
	dir, kind, name, err := staged(stage)
	if err != nil {
		return err
	}
	seen.Kind, seen.Name = kind, name
	entries, err := config.ReadOptionalDir(kind.Dir(a.home))
	if err != nil {
		return err
	}
	seen.Taken = taken(entries, name)
	if kind == config.SkillKind {
		s, err := config.ReadSkill(dir)
		seen.Description = s.Description
		return err
	}
	p, problem := config.ReadPlugin(dir)
	seen.Description, seen.StartHooks, seen.Error = p.Description, p.StartHooks, a.language().Error(problem)
	for _, s := range p.Skills {
		seen.Skills = append(seen.Skills, s.Name)
	}
	for _, path := range p.Rules {
		seen.Rules = append(seen.Rules, filepath.Base(path))
	}
	for _, part := range p.Unused {
		seen.Unused = append(seen.Unused, a.language().Error(part))
	}
	return nil
}

// dropLook forgets what the person looked at.
func (a *consoleAPI) dropLook(r *http.Request) (any, error) {
	stage, err := a.stage(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return okResult(dropStage(stage))
}

type itemText struct {
	Name string `json:"name"` // the file, from the folder of the item
	Text string `json:"text"`
}

// itemTexts reads what of an installed item goes to the model.
func (a *consoleAPI) itemTexts(kind config.ItemKind) endpoint {
	return func(r *http.Request) (any, error) {
		a.skillsMu.Lock()
		defer a.skillsMu.Unlock()
		dir, err := a.itemFolder(kind, r.PathValue("name"))
		if err != nil {
			return nil, err
		}
		paths := []string{filepath.Join(dir, "SKILL.md")}
		if kind == config.PluginKind {
			p, _ := config.ReadPlugin(dir) // The list tells what cannot be used.
			paths = p.Rules
			for _, s := range p.Skills {
				paths = append(paths, s.Path)
			}
		}
		texts := []itemText{}
		shown := dir
		if kind == config.SkillKind {
			shown = paths[0]
		}
		for _, path := range paths {
			data, err := fileio.ReadFile(path)
			if err != nil {
				return nil, clientError(err)
			}
			name, err := filepath.Rel(dir, path)
			if err != nil {
				return nil, err
			}
			texts = append(texts, itemText{filepath.ToSlash(name), string(data)})
		}
		return map[string]any{"path": shown, "files": texts}, nil
	}
}
