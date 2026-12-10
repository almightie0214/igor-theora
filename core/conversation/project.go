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
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (e *Engine) resolveProject(ctx context.Context, path string) (string, string, error) {
	if strings.TrimSpace(path) == "" {
		return "", "", errors.New("프로젝트 폴더를 지정하세요")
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
		return "", "", fmt.Errorf("프로젝트 폴더가 아님: %s", path)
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
	cmd, err := projectGit(ctx, path, "rev-parse", "--show-toplevel", "--path-format=absolute", "--git-path", "HEAD")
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

func (e *Engine) ProjectBranch(ctx context.Context, path string) (string, error) {
	_, branch, err := e.resolveProject(ctx, path)
	return branch, err
}

func projectGit(ctx context.Context, repo string, args ...string) (*exec.Cmd, error) {
	exe, err := gitops.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = repo
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool {
		key, _, _ := strings.Cut(strings.ToUpper(s), "=")
		return strings.HasPrefix(key, "GIT_") && key != "GIT_CEILING_DIRECTORIES"
	})
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	return cmd, nil
}

var contractNames = []string{"AGENTS.md", "CLAUDE.md"}

func contractEntry(ctx context.Context, repo, base string, names ...string) (name, blob string, err error) {
	cmd, err := projectGit(ctx, repo, append([]string{"ls-tree", "refs/heads/" + base, "--"}, names...)...)
	if err != nil {
		return "", "", err
	}
	data, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("base %s의 계약 조회 실패: %w", base, err)
	}
	// Git tree order puts AGENTS.md first. Only regular files are contracts.
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 4 && (fields[0] == "100644" || fields[0] == "100755") {
			return fields[3], fields[2], nil
		}
	}
	return "", "", nil
}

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

func contractPreview(ctx context.Context, repo, blob string) (string, error) {
	cmd, err := projectGit(ctx, repo, "cat-file", "blob", blob)
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	text, err := readContractPreview(stdout)
	_, drainErr := io.Copy(io.Discard, stdout)
	return text, errors.Join(err, drainErr, cmd.Wait())
}

func readContractPreview(r io.Reader) (string, error) {
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit {
		return strings.ToValidUTF8(string(data[:limit]), "") + "\n… (앞부분만 표시)", nil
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
			return "", errors.New("Git HEAD 형식 오류")
		}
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
	fmt.Fprintf(&b, "프로젝트 %s\n경로 %s\n", filepath.Base(c.Repo), c.Repo)
	if branch != "" {
		fmt.Fprintf(&b, "브랜치 %s\n", branch)
	}
	fmt.Fprintf(&b, "언어 %s\n", lang.Read(home))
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
