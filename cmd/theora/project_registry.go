package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// projectEntry is one registered project. The branch is not stored: the
// project's own settings own it, so the two can never disagree.
type projectEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	AddedAt string `json:"added_at"`
}

type projectRegistry struct {
	Projects []projectEntry `json:"projects"`
}

var (
	errProjectInvalid = errors.New("프로젝트 검증 실패")
	errProjectUnknown = errors.New("목록에 없는 프로젝트")
	errProjectBusy    = errors.New("프로젝트가 사용 중이다")
	errProjectExists  = errors.New("이미 추가된 프로젝트")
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
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".theora", "projects.json"), nil
}

// projectRegistryRead reads the list. An entry without a name is a format
// error: the name is the only way to select a project for later commands.
func projectRegistryRead() (projectRegistry, error) {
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
	if err := json.Unmarshal(data, &registry); err != nil {
		return projectRegistry{}, err
	}
	for _, entry := range registry.Projects {
		if strings.TrimSpace(entry.Name) == "" {
			return projectRegistry{}, fmt.Errorf("프로젝트 목록 형식: 이름이 없는 항목 %s", entry.Path)
		}
	}
	return registry, nil
}

// projectRegistryUpdate owns the list lock for one read-change-write. Callers
// do git and file work outside it because the lock fails immediately. The
// signal that follows names the home directory: the list is no single
// project's, so the console hub forwards it whatever path it names.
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
		return fmt.Errorf("프로젝트 목록 잠금 %s을 얻지 못했다: %w", lockPath, err)
	}
	defer func() { err = errors.Join(err, os.Remove(lockPath)) }()
	if err := lock.Close(); err != nil {
		return err
	}
	registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	if err := change(&registry); err != nil {
		return err
	}
	data, err := json.MarshalIndent(registry, "", "  ")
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
	sendChange(filepath.Dir(filepath.Dir(path)), []string{"projects"})
	return nil
}

// projectName is the default name: the directory's last element.
func projectName(name, path string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return filepath.Base(path)
}

// projectPathValue is the one spelling the list stores: the physical path of an
// existing directory, or the cleaned absolute path the procedure will create.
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

// projectFind locates one entry by name, ignoring case.
func projectFind(registry projectRegistry, name string) (int, error) {
	name = strings.TrimSpace(name)
	for i, entry := range registry.Projects {
		if strings.EqualFold(entry.Name, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%w: %q", errProjectUnknown, name)
}

// projectAvailable refuses a name or path the list already holds.
func projectAvailable(registry projectRegistry, name, path string) error {
	for _, entry := range registry.Projects {
		if strings.EqualFold(entry.Name, name) {
			return fmt.Errorf("%w: 이름 %q", errProjectExists, name)
		}
		if sameProjectPath(entry.Path, path) {
			return fmt.Errorf("%w: 경로 %s", errProjectExists, path)
		}
	}
	return nil
}

// projectBusy reports why a project must stay registered. The CLI and the
// console read the same files so both reach the same judgement.
func projectBusy(project string) string {
	if pid := readRunPID(project); pid > 0 {
		return fmt.Sprintf("엔진이 실행 중이다 (pid %d)", pid)
	}
	if state, err := readRunState(project); err == nil {
		var parent parentState
		if json.Unmarshal(state["parent"], &parent) == nil && parent.PID > 0 && processAlive(parent.PID) {
			return fmt.Sprintf("엔진이 실행 중이다 (pid %d)", parent.PID)
		}
	}
	if endpoint, err := readExecutionEndpoint(project); err == nil {
		return fmt.Sprintf("엔진이 실행 중이다 (pid %d)", endpoint.PID)
	}
	if pid := readUIPID(runtimePath(project, "ui.pid")); pid > 0 && processAlive(pid) {
		return fmt.Sprintf("콘솔이 실행 중이다 (pid %d)", pid)
	}
	return ""
}

// readRunPID reports the live engine child that holds run.lock.
func readRunPID(project string) int {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "data", "run.lock"))
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid < 1 || !processAlive(pid) {
		return 0
	}
	return pid
}

// projectBranchLabel is the read-only display form of a project's merge branch:
// an unreadable settings file still counts as present but shows no branch.
// Registration uses the strict projectSettingsBranch, which refuses it.
func projectBranchLabel(project string) (string, bool) {
	branch, hasSettings, err := projectSettingsBranch(project)
	if err != nil {
		return "", true
	}
	return branch, hasSettings
}

// projectList prints the list with the merge branch each project's own
// settings hold and whether those settings exist.
func projectList(out io.Writer) error {
	registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	if len(registry.Projects) == 0 {
		fmt.Fprintln(out, "추가된 프로젝트 없음")
	}
	for _, entry := range registry.Projects {
		settings, branch, reason := "없음", "—", projectBusy(entry.Path)
		value, hasSettings := projectBranchLabel(entry.Path)
		if hasSettings {
			settings = "있음"
		}
		if value != "" {
			branch = value
		}
		if reason != "" {
			branch += " (사용 중: " + reason + ")"
		}
		fmt.Fprintf(out, "%s\t%s\t%s\ttheora.json: %s\n", entry.Name, entry.Path, branch, settings)
	}
	return nil
}

// projectStamp is the list's recorded time for a new entry.
func projectStamp() string { return time.Now().Format(time.RFC3339) }
