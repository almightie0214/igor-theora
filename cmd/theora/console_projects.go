package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func consoleProjectsRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/projects", method: http.MethodGet, shell: true},
		{path: "/api/project/inspect", method: http.MethodGet, fetchSite: true,
			api: func(r *http.Request, _ *store.Store, _ string) (any, error, int) { return projectInspectAPI(r) }},
	}
}

// A test replaces this so the inspect read can be shown not to fetch or write.
var consoleProjectInspect = inspectProjectGit

// Validation only: a path add would refuse comes back as failures, not a created directory.
func projectInspectAPI(r *http.Request) (any, error, int) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid project query encoding"), 400
	}
	if len(query) != 1 || len(query["path"]) != 1 {
		return nil, consoleInvalid("path query is required"), 400
	}
	path := query.Get("path")
	if err := consoleProjectPathError(path); err != nil {
		return projectInspectInvalid(err), nil, 200
	}
	head := ""
	inspect := func(ctx context.Context, path string) (projectRepository, string, []error) {
		repo, current, failures := consoleProjectInspect(ctx, path)
		head = current
		return repo, current, failures
	}
	repo, branch, plan, failures := projectSetup(r.Context(), filepath.Clean(path), inspect)
	branches := []string{}
	if repo != nil && projectHasGit(path) {
		text, err := repo.LocalIndex(r.Context(), "", "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/")
		if err != nil {
			failures = append(failures, err)
		} else {
			branches = append(branches, strings.Fields(text)...)
			sort.Strings(branches)
		}
	}
	row := projectInspectRow(filepath.Clean(path), branch, plan, failures)
	row["branches"], row["head"] = branches, head
	return row, nil, 200
}

type consoleProjectSource struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Prefix  string         `json:"prefix"`
	Path    string         `json:"path"`
	Branch  string         `json:"branch"`
	Current bool           `json:"current"`
	Error   string         `json:"error,omitempty"`
	Busy    string         `json:"busy,omitempty"`
	Counts  map[string]int `json:"counts,omitempty"`
}

type consoleProjects struct {
	Sources []consoleProjectSource
	// A registry read failure must not hide the console's own project.
	Error string
}

var errConsoleProjectUnknown = errors.New("unknown project source")

// A failed registry entry stays visible; it does not abort the other reads.
func consoleProjectSources(project string) consoleProjects {
	registry, err := projectRegistryRead()
	result := consoleProjects{Sources: []consoleProjectSource{}}
	if err != nil {
		result.Error = fmt.Sprintf("read project registry: %v", err)
	}
	entries := append([]projectEntry{{Path: project, Prefix: goalDefaultPrefix}}, registry.Projects...)
	seen := make(map[string]int)
	for i, entry := range entries {
		path, failure := consoleProjectPath(entry.Path)
		name := entry.Name
		if i == 0 && name == "" {
			name = filepath.Base(entry.Path)
		}
		if index, found := seen[path]; found {
			// The startup row keeps its place; a registered copy supplies its name and prefix.
			if name != "" {
				result.Sources[index].Name = name
				result.Sources[index].Prefix = entry.Prefix
			}
			continue
		}
		source := consoleProjectSource{
			ID: fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.ToSlash(path)))), Name: name,
			Path: path, Prefix: entry.Prefix, Branch: projectDisplayBranch(path), Current: i == 0, Busy: projectBusy(path),
		}
		if failure == nil {
			var s *store.Store
			s, failure = consoleProjectRead(source.Path)
			if failure == nil {
				failure = s.Close()
			}
		}
		if failure != nil {
			source.Error = failure.Error()
		}
		seen[path] = len(result.Sources)
		result.Sources = append(result.Sources, source)
	}
	return result
}

func projectDisplayBranch(project string) string {
	branch, _ := projectBranchLabel(project)
	return branch
}

func consoleProjectPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return path, fmt.Errorf("registered project path must be absolute")
	}
	path = filepath.Clean(path)
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path, fmt.Errorf("resolve registered project: %w", err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return canonical, fmt.Errorf("inspect registered project: %w", err)
	}
	if !info.IsDir() {
		return canonical, fmt.Errorf("registered project is not a directory")
	}
	return canonical, nil
}

// Client input is never a path. An empty id is the startup project so links that omit a project still open.
func (p consoleProjects) resolve(id string) (consoleProjectSource, error) {
	for _, source := range p.Sources {
		if source.ID == id || id == "" && source.Current {
			return source, nil
		}
	}
	return consoleProjectSource{}, fmt.Errorf("%w: %q", errConsoleProjectUnknown, id)
}

// Even the current source gets an owned read-only connection; execution and configuration keep the console store.
func (p consoleProjects) open(id string) (*store.Store, error) {
	source, err := p.resolve(id)
	if err != nil {
		return nil, err
	}
	if source.Error != "" {
		return nil, fmt.Errorf("project %s cannot be read: %s", source.ID, source.Error)
	}
	return consoleProjectRead(source.Path)
}

func consoleProjectRead(project string) (*store.Store, error) {
	path, err := consoleProjectDatabase(project)
	if err != nil {
		return nil, err
	}
	return store.OpenReadOnly(path)
}

func consoleProjectDatabase(project string) (string, error) {
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve project database: %w", err)
	}
	rel, err := filepath.Rel(project, canonical)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("project database is outside registered project")
	}
	return canonical, nil
}
