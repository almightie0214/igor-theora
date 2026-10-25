package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

// The branch is not stored: the project's own settings own it, so the two cannot disagree.
type projectEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	AddedAt string `json:"added_at"`
	Prefix  string `json:"prefix"`
}

type projectRegistry struct {
	Projects []projectEntry `json:"projects"`
}

type projectError string

func (e projectError) Error() string { return lang.Text(lang.Current(), string(e)) }

var (
	errProjectInvalid = projectError("프로젝트 검증 실패")
	errProjectUnknown = projectError("목록에 없는 프로젝트")
	errProjectBusy    = projectError("프로젝트가 사용 중이다")
	errProjectExists  = projectError("이미 추가된 프로젝트")
)

// projectExit tells a request-level outcome (2) from a failed operation (1).
func projectExit(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	for _, request := range []error{errProjectInvalid, errProjectUnknown, errProjectBusy, errProjectExists} {
		if errors.Is(err, request) {
			return 2, err
		}
	}
	return 1, err
}

func projectRegistryFile() (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "projects.json"), nil
}

// An entry without a name is a format error: the name is the only way to select a project.
func projectRegistryRead() (projectRegistry, error) {
	language := lang.Current()
	var registry projectRegistry
	path, err := projectRegistryFile()
	if err != nil {
		return registry, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return registry, nil
	}
	if err != nil {
		return registry, err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return projectRegistry{}, errors.New(lang.Text(language, "프로젝트 목록 형식: 배열 또는 객체가 필요하다"))
	}
	switch data[0] {
	case '[':
		err = json.Unmarshal(data, &registry.Projects)
	case '{':
		err = json.Unmarshal(data, &registry)
	default:
		err = errors.New(lang.Text(language, "프로젝트 목록 형식: 배열 또는 객체가 필요하다"))
	}
	if err != nil {
		return projectRegistry{}, err
	}
	for _, entry := range registry.Projects {
		if strings.TrimSpace(entry.Name) == "" {
			return projectRegistry{}, fmt.Errorf(lang.Text(language, "프로젝트 목록 형식: 이름이 없는 항목 %s"), entry.Path)
		}
	}
	if err := projectPrefixes(&registry); err != nil {
		return projectRegistry{}, err
	}
	return registry, nil
}

// One read-change-write under a lock that fails immediately, so git stays outside it.
// The signal names the home directory: the list is no single project's, so the hub forwards whatever path it names.
func projectRegistryUpdate(change func(*projectRegistry) error) (err error) {
	path, err := projectRegistryFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lockPath := path + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf(lang.Text(lang.Current(), "프로젝트 목록 잠금 %s을 얻지 못했다: %w"), lockPath, err)
	}
	defer func() {
		err = errors.Join(err, os.Remove(lockPath))
		if err == nil {
			sendChange(filepath.Dir(filepath.Dir(path)), []string{"projects"})
			connectProjectWake("", "")
		}
	}()
	if err := lock.Close(); err != nil {
		return err
	}
	registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	previous := slices.Clone(registry.Projects)
	if err := change(&registry); err != nil {
		return err
	}
	if err := projectPrefixes(&registry); err != nil {
		return err
	}
	if err := projectSeedNewPaths(previous, registry.Projects); err != nil {
		return err
	}
	// An array makes readers without prefix support fail instead of deleting stored prefixes.
	if registry.Projects == nil {
		registry.Projects = []projectEntry{}
	}
	data, err := json.MarshalIndent(registry.Projects, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "projects-")
	if err != nil {
		return err
	}
	defer func() {
		if e := os.Remove(file.Name()); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}()
	_, err = file.Write(append(data, '\n'))
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return nil
}

// Only admitted paths are seeded, before the list makes them visible to the engine.
func projectSeedNewPaths(previous, next []projectEntry) error {
	for _, entry := range next {
		if slices.ContainsFunc(previous, func(old projectEntry) bool { return sameProjectPath(old.Path, entry.Path) }) {
			continue
		}
		target, err := consoleTargetOpen("", consoleProjectSource{Path: entry.Path, ID: entry.Name})
		if err != nil {
			return err
		}
		err = errors.Join(telegramSeedProject(context.Background(), target.Store, entry.Path, 0), target.Store.Close())
		if err != nil {
			return err
		}
	}
	return nil
}

func projectName(name, path string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return filepath.Base(path)
}

// The list stores one spelling: the physical path of an existing directory, or the cleaned absolute path to create.
func projectPathValue(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return filepath.Clean(path), nil
	}
	if !info.IsDir() {
		return filepath.Clean(path), nil
	}
	return gitops.PhysicalPath(path)
}

func sameProjectPath(a, b string) bool {
	left, err := projectPathValue(a)
	if err != nil {
		left = filepath.Clean(a)
	}
	right, err := projectPathValue(b)
	if err != nil {
		right = filepath.Clean(b)
	}
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func projectFind(registry projectRegistry, name string) (int, error) {
	name = strings.TrimSpace(name)
	for i, entry := range registry.Projects {
		if strings.EqualFold(entry.Name, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%w: %q", errProjectUnknown, name)
}

func projectAvailable(registry projectRegistry, name, path string) error {
	language := lang.Current()
	for _, entry := range registry.Projects {
		if strings.EqualFold(entry.Name, name) {
			return fmt.Errorf(lang.Text(language, "%w: 이름 %q"), errProjectExists, name)
		}
		if sameProjectPath(entry.Path, path) {
			return fmt.Errorf(lang.Text(language, "%w: 경로 %s"), errProjectExists, path)
		}
	}
	return nil
}

// The CLI and the console read the same files, so both reach the same judgement.
func projectBusy(project string) string {
	language := lang.Current()
	if pid := readUIPID(runtimePath(project, "ui.pid")); pid > 0 && processAlive(pid) {
		return fmt.Sprintf(lang.Text(language, "콘솔이 실행 중이다 (pid %d)"), pid)
	}
	return ""
}

// An unreadable settings file still counts as present but shows no branch; registration refuses it.
func projectBranchLabel(project string) (string, bool) {
	branch, hasSettings, err := projectSettingsBranch(project)
	if err != nil {
		return "", true
	}
	return branch, hasSettings
}

func projectList(out io.Writer) error {
	language := lang.Current()
	registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	if len(registry.Projects) == 0 {
		fmt.Fprintln(out, lang.Text(language, "추가된 프로젝트 없음"))
	}
	for _, entry := range registry.Projects {
		settings, branch, reason := lang.Text(language, "없음"), "—", projectBusy(entry.Path)
		value, hasSettings := projectBranchLabel(entry.Path)
		if hasSettings {
			settings = lang.Text(language, "있음")
		}
		if value != "" {
			branch = value
		}
		if reason != "" {
			branch += fmt.Sprintf(lang.Text(language, " (사용 중: %s)"), reason)
		}
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\ttheora.json: %s\n", entry.Name, entry.Prefix, entry.Path, branch, settings)
	}
	return nil
}

func projectStamp() string { return time.Now().Format(time.RFC3339) }
