package conversation

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/gitops"
)

const searchLimit = 200

func search(ctx context.Context, project, pattern, path, glob string, canRead func(string) (bool, error)) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("검색 정규식 오류: %w", err)
	}
	if _, err := filepath.Match(glob, ""); err != nil {
		return "", fmt.Errorf("검색 파일 패턴 오류: %w", err)
	}
	root, err := searchRoot(project, path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	var hits []string
	visit := func(name string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if !searchGlob(glob, name, rel) {
			return nil
		}
		// The session has already authorized the explicit search target.
		if name != root {
			ok, err := canRead(name)
			if err != nil || !ok {
				return err
			}
		}
		display, err := filepath.Rel(project, name)
		if err != nil {
			display = name
		}
		lines, err := searchFile(ctx, name, filepath.ToSlash(display), re, searchLimit-len(hits))
		if err != nil {
			return err
		}
		hits = append(hits, lines...)
		if len(hits) == searchLimit {
			return fs.SkipAll
		}
		return nil
	}
	if info.IsDir() {
		err = searchFiles(ctx, root, visit)
	} else {
		err = visit(root)
	}
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return "", err
	}
	return strings.Join(hits, "\n"), nil
}

func searchRoot(project, name string) (string, error) {
	name = filepath.FromSlash(name)
	if name == "~" || strings.HasPrefix(name, "~"+string(filepath.Separator)) {
		profile, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(profile, strings.TrimPrefix(name[1:], string(filepath.Separator))), nil
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name), nil
	}
	return filepath.Join(project, name), nil
}

func searchGlob(glob, name, rel string) bool {
	if glob == "" {
		return true
	}
	target := filepath.Base(name)
	if strings.ContainsAny(glob, `/\`) {
		target = rel
	}
	ok, _ := filepath.Match(strings.ToLower(filepath.FromSlash(glob)), strings.ToLower(target))
	return ok
}

func searchFiles(ctx context.Context, root string, visit func(string) error) error {
	actual, err := gitops.PhysicalPath(root)
	if err != nil {
		return err
	}
	if root != actual {
		visitAlias := visit
		alias := root
		visit = func(name string) error {
			rel, err := filepath.Rel(actual, name)
			if err != nil {
				return err
			}
			return visitAlias(filepath.Join(alias, rel))
		}
		root = actual
	}
	for dir := root; ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return searchGitFiles(ctx, root, visit)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if strings.EqualFold(entry.Name(), ".git") || strings.EqualFold(entry.Name(), "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		return visit(name)
	})
}

func searchGitFiles(ctx context.Context, root string, visit func(string) error) error {
	git, err := gitops.Executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, git, "-c", "core.fsmonitor=false", "ls-files", "-co", "--exclude-standard", "--deduplicate", "-z")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git ls-files 실패: %w", err)
	}
	for name := range bytes.SplitSeq(bytes.TrimSuffix(data, []byte{0}), []byte{0}) {
		if len(name) > 0 {
			if err := visit(filepath.Join(root, string(name))); err != nil {
				return err
			}
		}
	}
	return nil
}

func searchFile(ctx context.Context, name, display string, re *regexp.Regexp, remaining int) ([]string, error) {
	f, err := os.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, err
	}
	reader := bufio.NewReader(f)
	prefix, err := reader.Peek(reader.Size())
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if bytes.IndexByte(prefix, 0) >= 0 {
		return nil, nil
	}
	return searchLines(ctx, reader, display, re, remaining)
}

func searchLines(ctx context.Context, reader *bufio.Reader, display string, re *regexp.Regexp, remaining int) ([]string, error) {
	var hits []string
	for line := 1; ; line++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := reader.ReadBytes('\n')
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return nil, nil
		}
		if len(data) > 0 && len(hits) < remaining {
			data = bytes.TrimSuffix(bytes.TrimSuffix(data, []byte("\n")), []byte("\r"))
			if re.Match(data) {
				hits = append(hits, fmt.Sprintf("%s:%d:%s", display, line, data))
			}
		}
		if errors.Is(err, io.EOF) {
			return hits, nil
		}
		if err != nil {
			return nil, err
		}
	}
}
