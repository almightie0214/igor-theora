package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

type consoleProjectSource struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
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

// consoleProjectSources uses only the server's startup path and existing
// registry. Failed entries remain visible instead of aborting other reads.
func consoleProjectSources(project string) consoleProjects {
	registry, err := projectRegistryRead()
	result := consoleProjects{Sources: []consoleProjectSource{}}
	if err != nil {
		result.Error = fmt.Sprintf("read project registry: %v", err)
	}
	entries := append([]projectEntry{{Path: project}}, registry.Projects...)
	seen := make(map[string]int)
	for i, entry := range entries {
		path, failure := consoleProjectPath(entry.Path)
		name := entry.Name
		if i == 0 && name == "" {
			name = filepath.Base(entry.Path)
		}
		if index, found := seen[path]; found {
			// The startup row keeps its place; a registered copy supplies its name
			// and its busy reason.
			if name != "" {
				result.Sources[index].Name = name
			}
			continue
		}
		source := consoleProjectSource{
			ID: fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.ToSlash(path)))), Name: name,
			Path: path, Branch: projectDisplayBranch(path), Current: i == 0, Busy: projectBusy(path),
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

// resolve never interprets client input as a path. Empty IDs retain the startup
// project for links created before project selection was available.
func (p consoleProjects) resolve(id string) (consoleProjectSource, error) {
	for _, source := range p.Sources {
		if source.ID == id || id == "" && source.Current {
			return source, nil
		}
	}
	return consoleProjectSource{}, fmt.Errorf("%w: %q", errConsoleProjectUnknown, id)
}

// open returns an owned read-only connection, including for the current source.
// Execution and configuration continue to use the original console store.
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
