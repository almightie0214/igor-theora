package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

type Task struct {
	ID          string           `json:"-"`
	Repo        string           `json:"repo"`
	Base        string           `json:"base"`
	Outcome     string           `json:"outcome"`
	Criteria    []gate.Criterion `json:"criteria"`
	OutOfScope  []string         `json:"out_of_scope"`
	Constraints []string         `json:"constraints"`
	DenyRead    []string         `json:"deny_read"`
	Exclude     []string         `json:"exclude"`
}

func Load(path string) (Task, error) {
	var g Task
	f, err := os.Open(path)
	if err != nil {
		return g, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&g); err != nil {
		return g, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return g, errors.New("expected one Task JSON object")
	}
	if err := g.validate(); err != nil {
		return g, err
	}
	if !filepath.IsAbs(g.Repo) {
		g.Repo = filepath.Join(filepath.Dir(path), g.Repo)
	}
	g.Repo, err = filepath.Abs(g.Repo)
	return g, err
}

func Add(ctx context.Context, g *Task, db *store.Store) (string, error) {
	if err := ValidateTask(ctx, g); err != nil {
		return "", err
	}
	repo := fileio.NormalizedPath(g.Repo)
	if g.ID != "" {
		return db.UpdateTask(g.ID, repo, g.Base, g)
	}
	id, err := db.AddTask(repo, g.Base, g)
	if err != nil {
		return "", err
	}
	g.ID = id
	return "등록", nil
}

func ValidateTask(ctx context.Context, g *Task) error {
	if err := g.validate(); err != nil {
		return err
	}
	var err error
	g.Repo, err = filepath.Abs(g.Repo)
	if err != nil {
		return err
	}
	return validateBase(ctx, *g)
}

func (g Task) validate() error {
	if strings.TrimSpace(g.Repo) == "" || strings.TrimSpace(g.Base) == "" || strings.TrimSpace(g.Outcome) == "" {
		return errors.New("Task requires nonempty repo, base and outcome")
	}
	if len(g.Criteria) == 0 {
		return errors.New("Task requires at least one criterion")
	}
	for _, c := range g.Criteria {
		if strings.TrimSpace(c.Text) == "" || (c.Verify != "auto" && c.Verify != "review") {
			return errors.New("each criterion needs text and verify (auto or review)")
		}
	}
	for _, p := range g.DenyRead {
		if !filepath.IsAbs(p) {
			return fmt.Errorf("deny_read path must be absolute: %q", p)
		}
	}
	return nil
}
func (g Task) needsAcceptance() bool {
	return slices.ContainsFunc(g.Criteria, func(c gate.Criterion) bool { return c.Verify == "auto" })
}

func (g Task) brief() string {
	return "# Task\n" + jsonText(map[string]any{"outcome": g.Outcome, "criteria": g.Criteria, "out_of_scope": g.OutOfScope, "constraints": g.Constraints})
}

// All model-facing facts are structs or collections of JSON primitives.
func jsonText(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
