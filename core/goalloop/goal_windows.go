package goalloop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
)

type Goal struct {
	ID          string           `json:"id"`
	Repo        string           `json:"repo"`
	Base        string           `json:"base"`
	Outcome     string           `json:"outcome"`
	Criteria    []gate.Criterion `json:"criteria"`
	OutOfScope  []string         `json:"out_of_scope"`
	Constraints []string         `json:"constraints"`
	DenyRead    []string         `json:"deny_read"`
	Exclude     []string         `json:"exclude"`
	Tokens      int              `json:"tokens"`
}

func Load(path string) (Goal, error) {
	var g Goal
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
		return g, errors.New("expected one Goal JSON object")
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

var goalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (g Goal) validate() error {
	if !goalID.MatchString(g.ID) || strings.TrimSpace(g.Repo) == "" || strings.TrimSpace(g.Base) == "" || strings.TrimSpace(g.Outcome) == "" {
		return errors.New("Goal requires a valid id and nonempty repo, base and outcome")
	}
	if g.Tokens < 0 || len(g.Criteria) == 0 {
		return errors.New("Goal requires nonnegative tokens and at least one criterion")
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
func (g Goal) needsAcceptance() bool {
	return slices.ContainsFunc(g.Criteria, func(c gate.Criterion) bool { return c.Verify == "auto" })
}

func (g Goal) brief() string {
	return "# Goal\n" + jsonText(map[string]any{"outcome": g.Outcome, "criteria": g.Criteria, "out_of_scope": g.OutOfScope, "constraints": g.Constraints})
}

// All model-facing facts are structs or collections of JSON primitives.
func jsonText(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
