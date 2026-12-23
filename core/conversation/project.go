package conversation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (e *Engine) resolveProject(ctx context.Context, path string) (string, string, error) {
	if strings.TrimSpace(path) == "" {
		return "", "", lang.Errorf("프로젝트 폴더를 지정하세요")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", lang.Errorf("프로젝트 폴더가 아님: %s", path)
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
	cmd, err := gitops.ProjectCommand(ctx, path, "rev-parse", "--show-toplevel", "--path-format=absolute", "--git-path", "HEAD")
	if err != nil {
		return "", "", err
	}
	out, err := cmd.Output()
	if err != nil {
		if gitops.NotRepository(err) {
			if _, markerErr := os.Lstat(filepath.Join(path, ".git")); errors.Is(markerErr, os.ErrNotExist) {
				return key, "", nil
			}
		}
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			err = gitops.CommandError(cmd.Args[1:], err, exit.Stderr)
		}
		return "", "", lang.Errorf("Git 작업 폴더를 확인할 수 없음 (%s): %w", path, err)
	}
	root, head, ok := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if !ok {
		return "", "", lang.Errorf("Git HEAD 경로를 찾을 수 없음")
	}
	// Preserve the registered project spelling when it is a linked directory.
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		key = fileio.NormalizedPath(strings.TrimSpace(root))
	}
	e.heads[key] = strings.TrimSpace(head)
	branch, err := currentBranch(e.heads[key])
	return key, branch, err
}

func (e *Engine) ProjectBranch(ctx context.Context, path string) (string, error) {
	_, branch, err := e.resolveProject(ctx, path)
	return branch, err
}

var contractNames = []string{"AGENTS.md", "CLAUDE.md"}

func localContract(repo string) (name, text, digest string, err error) {
	for _, name := range contractNames {
		path := filepath.Join(repo, name)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			continue
		}
		if err != nil {
			return "", "", "", err
		}
		f, err := os.Open(path)
		if err != nil {
			return "", "", "", err
		}
		h := sha256.New()
		text, err := readContractPreview(io.TeeReader(f, h))
		_, restErr := io.Copy(h, f)
		return name, text, hex.EncodeToString(h.Sum(nil)), errors.Join(err, restErr, f.Close())
	}
	return "", "", "", nil
}

const contractLimit = 16 << 10

func readContractPreview(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, contractLimit+1))
	if err != nil {
		return "", err
	}
	if len(data) > contractLimit {
		return strings.ToValidUTF8(string(data[:contractLimit]), "") + "\n… (앞부분만 표시)", nil
	}
	return string(data), nil
}
func currentBranch(head string) (string, error) {
	data, err := os.ReadFile(head)
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(branch, "ref: refs/heads/"); ok {
		if ref == "" {
			return "", lang.Errorf("Git HEAD 형식 오류")
		}
		branch = ref
	} else {
		if len(branch) != 40 && len(branch) != 64 {
			return "", lang.Errorf("Git HEAD 형식 오류")
		}
		if _, err := hex.DecodeString(branch); err != nil {
			return "", lang.Errorf("Git HEAD 형식 오류")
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
	fmt.Fprintf(&b, "프로젝트 %s\n경로 %s\n", filepath.Base(c.Repo), c.Repo)
	if branch != "" {
		fmt.Fprintf(&b, "브랜치 %s\n", branch)
	}
	fmt.Fprintf(&b, "언어 %s\n", config.Language(home))
	if c.Task != "" {
		fmt.Fprintf(&b, "연결된 Task %s\n", c.Task)
	}
	for _, p := range []struct{ title, path string }{{"사용자 기억", filepath.Join(home, "memory", "user.md")}, {"프로젝트 기억", filepath.Join(parent, "memory.md")}} {
		fmt.Fprintf(&b, "%s 경로 %s\n", p.title, p.path)
		body, missing, err := l.optionalText(p.path)
		if err != nil {
			return "", "", "", err
		}
		if body != "" {
			fmt.Fprintf(&b, "# %s\n%s\n", p.title, body)
		} else if missing {
			fmt.Fprintf(&b, "(%s 파일 없음; 읽을 필요 없음)\n", p.title)
		}
	}
	b.WriteString(skillInput(home))
	for i, name := range contractNames {
		body, missing, err := l.optionalText(filepath.Join(c.Repo, name))
		if err != nil {
			return "", "", "", err
		}
		if missing {
			fmt.Fprintf(&b, "(%s 파일 없음; 읽을 필요 없음)\n", name)
		}
		if i == 0 {
			agents = body
		} else {
			claude = body
		}
	}
	return b.String(), agents, claude, nil
}

func (l *live) optionalText(path string) (text string, missing bool, err error) {
	l.settings.Lock()
	rules, err := l.loadRules()
	l.settings.Unlock()
	if err != nil {
		return "", false, err
	}
	if rules.Decide(l.c.Repo, l.c.Mode, "read", path).Effect != "allow" {
		return "", false, nil
	}
	b, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", true, nil
	}
	return string(b), false, err
}
