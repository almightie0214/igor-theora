package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func projectArguments(a arguments) error {
	if a.command == "project add" && len(a.values) == 1 && strings.TrimSpace(a.values[0]) == "" {
		return errors.New("--project must not be blank (project path)")
	}
	return nil
}

func projectCommand(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
	if a.command == "project list" {
		err := projectList(out)
		return resultCode(err), err
	}
	path := a.values[0]
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	a.project = filepath.Clean(path)
	return projectAdd(ctx, a, cwd, out)
}

func projectAdd(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
	return projectAddWithGit(ctx, a, cwd, out, inspectProjectGit)
}

var errProjectAdded = errors.New("이미 추가된 프로젝트: config already exists")

func projectAddWithGit(ctx context.Context, a arguments, cwd string, out io.Writer, inspect func(context.Context, string, string) (projectRepository, []error)) (int, error) {
	path := filepath.Join(a.project, ".theora", "config", "theora.json")
	if _, err := os.Lstat(path); err == nil {
		return 1, errProjectAdded
	} else if !errors.Is(err, os.ErrNotExist) {
		return 1, err
	}
	r, failures := inspect(ctx, a.project, a.branch)
	if r != nil {
		failures = append(failures, projectTargetChecks(ctx, r, a)...)
	}
	if len(failures) > 0 {
		for _, err := range failures {
			fmt.Fprintln(out, err)
		}
		return 2, errors.New("프로젝트 검증 실패")
	}
	run := func(index string, args ...string) (string, error) { return r.LocalIndex(ctx, index, args...) }
	return projectCreate(a, cwd, out, run)
}

func gitExit(err error, code int) bool {
	var status *exec.ExitError
	return errors.As(err, &status) && status.ExitCode() == code
}

func projectTargetChecks(ctx context.Context, r projectRepository, a arguments) []error {
	failures := projectFileChecks(a.project)
	if _, err := os.Lstat(filepath.Join(a.project, ".git")); errors.Is(err, os.ErrNotExist) {
		return failures
	}
	branch, err := r.LocalIndex(ctx, "", "symbolic-ref", "-q", "--short", "HEAD")
	if err != nil && !gitExit(err, 1) {
		failures = append(failures, err)
	} else if branch != "" && branch != a.branch {
		failures = append(failures, fmt.Errorf("HEAD가 %s다: %s로 checkout한 뒤 다시 실행", branch, a.branch))
	}
	run := func(index string, args ...string) (string, error) { return r.LocalIndex(ctx, index, args...) }
	if err := projectDirtyTargets(run, a.branch); err != nil {
		failures = append(failures, err)
	}
	return failures
}

func projectDirtyTargets(run projectGit, branch string) error {
	status, err := run("", "status", "--porcelain", "--untracked-files=no", "--", ".gitignore", "theora.gate.json")
	if err != nil {
		return err
	}
	head, err := projectHead(run, branch)
	if err != nil {
		return err
	}
	if head == "" && status == "" {
		status, err = run("", "ls-files", "--", ".gitignore", "theora.gate.json")
		if err != nil {
			return err
		}
	}
	if status != "" {
		return errors.New(".gitignore·theora.gate.json에 commit되지 않은 변경이 있다: commit하거나 되돌린 뒤 다시 실행")
	}
	return nil
}

func projectFileChecks(project string) []error {
	var failures []error
	// Refuse redirected files and state directories before any project writes.
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora", ".theora/config", ".theora/tmp"} {
		info, err := os.Lstat(filepath.Join(project, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, err)
		} else if err == nil {
			directory := strings.HasPrefix(name, ".theora")
			valid := info.Mode().IsRegular()
			if directory {
				valid = info.IsDir()
			}
			if !valid {
				failures = append(failures, fmt.Errorf("%s must be a %s, not a link", name, map[bool]string{true: "directory", false: "regular file"}[directory]))
			}
		}
	}
	return failures
}

type projectGit func(index string, args ...string) (string, error)

func projectCreate(a arguments, cwd string, out io.Writer, run projectGit) (int, error) {
	gitState := "already a repo"
	if _, err := os.Stat(filepath.Join(a.project, ".git")); errors.Is(err, os.ErrNotExist) {
		if _, err := run("", "init", "-b", a.branch); err != nil {
			return 1, err
		}
		gitState = "initialized"
	}
	head, err := projectHead(run, a.branch)
	if err != nil {
		return 1, err
	}
	changed, gateState, err := projectFiles(a.project, out)
	if err != nil {
		return 1, err
	}
	files := changed
	if head == "" {
		files = []string{".gitignore"}
		if gateState != "없음" {
			files = append(files, "theora.gate.json")
		}
	}
	commit := "none"
	if len(files) > 0 {
		commit, err = projectCommit(a, head, files, run)
		if err != nil {
			return 1, err
		}
		commit = commit[:12]
	}
	if err := initialize(a, cwd); err != nil {
		return 1, err
	}
	fmt.Fprintln(out, "+ .theora/config/theora.json")
	fmt.Fprintf(out, "gate: %s\ngit: %s\ncommit: %s\n", gateState, gitState, commit)
	if err := projectRecord(a); err != nil {
		fmt.Fprintf(out, "목록: WARN %s\n", err)
	} else {
		fmt.Fprintln(out, "목록: 기록됨")
		sendChange(a.project, []string{"projects"})
	}
	fmt.Fprintln(out, "계약을 이 프로젝트에 맞게 바꾸려면 .theora/AGENTS.md 또는 .theora/roles/<role>/agent.md를 둔다 (없으면 Theora 것을 쓴다)")
	return 0, nil
}

func projectHead(run projectGit, branch string) (string, error) {
	if _, err := run("", "show-ref", "--verify", "--quiet", "refs/heads/"+branch); gitExit(err, 1) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return run("", "rev-parse", "--verify", "refs/heads/"+branch+"^{commit}")
}

func projectFiles(project string, out io.Writer) ([]string, string, error) {
	path := filepath.Join(project, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	kept := false
	for _, line := range strings.Split(string(data), "\n") {
		// Leading whitespace is part of a Git pattern. Trimming an escaped
		// trailing space leaves its backslash, so it cannot match these rules.
		line = strings.TrimRight(strings.TrimSuffix(line, "\r"), " ")
		kept = kept || line == ".theora/" || line == "/.theora/"
	}
	var changed []string
	if !kept {
		if len(data) > 0 && data[len(data)-1] != '\n' {
			data = append(data, '\n')
		}
		data = append(data, []byte(".theora/\n")...)
		if err := os.WriteFile(path, data, 0644); err != nil {
			return nil, "", err
		}
		changed = append(changed, ".gitignore")
	}
	projectFileLine(out, ".gitignore", !kept)
	gatePath := filepath.Join(project, "theora.gate.json")
	_, before := os.Stat(gatePath)
	if err := draftGate(project, io.Discard); err != nil {
		return nil, "", err
	}
	if _, err := os.Stat(gatePath); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(out, "gate 없음: 검사를 두려면 theora.gate.json을 commit하라 (형식: https://github.com/almightie0214/igor-theora/blob/main/README.md#설정과-문서)")
		return changed, "없음", nil
	} else if err != nil {
		return nil, "", err
	}
	created := errors.Is(before, os.ErrNotExist)
	projectFileLine(out, "theora.gate.json", created)
	if created {
		changed = append(changed, "theora.gate.json")
	}
	return changed, "초안", nil
}

func projectFileLine(out io.Writer, name string, changed bool) {
	if changed {
		fmt.Fprintln(out, "+ "+name)
	} else {
		fmt.Fprintln(out, "· "+name+" (kept)")
	}
}

func projectCommit(a arguments, head string, files []string, run projectGit) (commit string, err error) {
	tmp := filepath.Join(a.project, ".theora", "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(tmp, "project-index-")
	if err != nil {
		return "", err
	}
	index := file.Name()
	if err := errors.Join(file.Close(), os.Remove(index)); err != nil {
		return "", err
	}
	defer func() {
		if removeErr := os.Remove(index); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	base := head
	if base == "" {
		base = "--empty"
	}
	if _, err := run(index, "read-tree", base); err != nil {
		return "", err
	}
	if _, err := run(index, append([]string{"update-index", "--add", "--"}, files...)...); err != nil {
		return "", err
	}
	tree, err := run(index, "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"-c", "user.name=Theora", "-c", "user.email=theora@local", "commit-tree", tree}
	if head != "" {
		args = append(args, "-p", head)
	}
	commit, err = run(index, append(args, "-m", "Theora project add")...)
	if err != nil {
		return "", err
	}
	old := head
	if old == "" {
		old = strings.Repeat("0", len(commit))
	}
	if _, err := run(index, "update-ref", "--no-deref", "refs/heads/"+a.branch, commit, old); err != nil {
		return "", fmt.Errorf("commit 게시 거부: head가 바뀌었을 수 있다. 확인한 뒤 다시 실행: %w", err)
	}
	branch, err := run("", "symbolic-ref", "-q", "--short", "HEAD")
	if err != nil && !gitExit(err, 1) {
		return "", err
	}
	if branch == a.branch {
		_, err = run("", append([]string{"reset", "-q", "--"}, files...)...)
	}
	return commit, err
}

func initialize(a arguments, cwd string) (err error) {
	path := filepath.Join(a.project, ".theora", "config", "theora.json")
	cfg := config.Default(a.project, config.DefaultRoles(cwd))
	cfg.Project.Branch = a.branch
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("config initialization already active or inaccessible: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(lock.Name())) }()
	if err := lock.Close(); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("config already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return config.Save(path, cfg)
}

type projectEntry struct {
	Path    string `json:"path"`
	Branch  string `json:"branch"`
	AddedAt string `json:"added_at"`
}

type projectRegistry struct {
	Projects []projectEntry `json:"projects"`
}

func projectRegistryRead() (string, projectRegistry, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", projectRegistry{}, err
	}
	path := filepath.Join(home, ".theora", "projects.json")
	data, err := os.ReadFile(path)
	var registry projectRegistry
	if errors.Is(err, os.ErrNotExist) {
		return path, registry, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &registry)
	}
	return path, registry, err
}

func projectRecord(a arguments) (err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".theora", "projects.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("프로젝트 목록 기록 잠금을 얻지 못했다: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(lock.Name())) }()
	if err := lock.Close(); err != nil {
		return err
	}
	_, registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	for _, entry := range registry.Projects {
		if entry.Path == a.project {
			return nil
		}
	}
	registry.Projects = append(registry.Projects, projectEntry{a.project, a.branch, time.Now().Format(time.RFC3339)})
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
	return os.Rename(file.Name(), path)
}

func projectList(out io.Writer) error {
	_, registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	if len(registry.Projects) == 0 {
		fmt.Fprintln(out, "추가된 프로젝트 없음")
	}
	for _, entry := range registry.Projects {
		state := "없음"
		if _, err := os.Stat(filepath.Join(entry.Path, ".theora", "config", "theora.json")); err == nil {
			state = "있음"
		}
		fmt.Fprintf(out, "%s\t%s\ttheora.json: %s\n", entry.Path, entry.Branch, state)
	}
	return nil
}
