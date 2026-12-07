package conversation

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (e *Engine) repository(ctx context.Context, path string) (string, string, error) {
	if strings.TrimSpace(path) == "" {
		return "", "", errors.New("프로젝트 폴더를 지정하세요")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	e.projects.Lock()
	defer e.projects.Unlock()
	key := fileio.NormalizedPath(path)
	if head := e.heads[key]; head != "" {
		if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			branch, err := currentBranch(head)
			if !errors.Is(err, os.ErrNotExist) {
				return key, branch, err
			}
		}
		delete(e.heads, key)
	}
	exe, err := gitops.Executable()
	if err != nil {
		return "", "", err
	}
	cmd := exec.CommandContext(ctx, exe, "rev-parse", "--show-toplevel", "--path-format=absolute", "--git-path", "HEAD")
	cmd.Dir = path
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(strings.ToUpper(s), "GIT_") })
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("Git 작업 폴더를 확인할 수 없음 (%s): %w", path, err)
	}
	root, head, ok := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if !ok {
		return "", "", errors.New("Git HEAD 경로를 찾을 수 없음")
	}
	// Preserve the registered project spelling when it is a linked directory.
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		key = fileio.NormalizedPath(strings.TrimSpace(root))
	}
	e.heads[key] = strings.TrimSpace(head)
	branch, err := currentBranch(e.heads[key])
	return key, branch, err
}
func currentBranch(head string) (string, error) {
	data, err := os.ReadFile(head)
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(branch, "ref: refs/heads/"); ok {
		branch = ref
	} else {
		if len(branch) != 40 && len(branch) != 64 {
			return "", errors.New("Git HEAD 형식 오류")
		}
		if _, err := hex.DecodeString(branch); err != nil {
			return "", errors.New("Git HEAD 형식 오류")
		}
		branch = branch[:12]
	}
	return branch, nil
}

func (l *live) firstInput(branch string) (brief, agents, claude string, err error) {
	home, c := l.Home, l.c
	if err := os.MkdirAll(filepath.Join(home, "memory"), 0700); err != nil {
		return "", "", "", err
	}
	parent := filepath.Dir(filepath.Dir(c.Dir))
	var b strings.Builder
	fmt.Fprintf(&b, "프로젝트 %s\n경로 %s\n브랜치 %s\n언어 %s\n", filepath.Base(c.Repo), c.Repo, branch, lang.Read(home))
	if c.Task != "" {
		fmt.Fprintf(&b, "연결된 Task %s\n", c.Task)
	}
	for _, p := range []struct{ title, path string }{{"사용자 기억", filepath.Join(home, "memory", "user.md")}, {"프로젝트 기억", filepath.Join(parent, "memory.md")}} {
		fmt.Fprintf(&b, "%s 경로 %s\n", p.title, p.path)
		body, err := l.optionalText(p.path)
		if err != nil {
			return "", "", "", err
		}
		if body != "" {
			fmt.Fprintf(&b, "# %s\n%s\n", p.title, body)
		}
	}
	agents, err = l.optionalText(filepath.Join(c.Repo, "AGENTS.md"))
	if err != nil {
		return "", "", "", err
	}
	claude, err = l.optionalText(filepath.Join(c.Repo, "CLAUDE.md"))
	return b.String(), agents, claude, err
}

func (l *live) optionalText(path string) (string, error) {
	l.settings.Lock()
	rules, err := l.loadRules()
	l.settings.Unlock()
	if err != nil {
		return "", err
	}
	if rules.Decide(l.c.Repo, l.c.Mode, "read", path).Effect != "allow" {
		return "", nil
	}
	b, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}
