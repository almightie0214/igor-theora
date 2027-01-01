package gitops

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// hideWindow starts Git without a console. CREATE_NO_WINDOW would start a conhost.exe beside every Git, which takes longer
// than most of these commands. A hidden one is also a window that the desktop keeps. Git and its sh give what they start
// a console that the desktop does not see.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
}

func installedGitPaths() []string {
	var paths []string
	for _, source := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
		{registry.CURRENT_USER, `Environment`},
	} {
		key, err := registry.OpenKey(source.root, source.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, err := key.GetStringValue("Path")
		key.Close()
		if err != nil {
			continue
		}
		value, err = registry.ExpandString(value)
		if err == nil {
			paths = append(paths, value)
		}
	}
	return paths
}

func executablePath() (string, error) {
	if config.Tools.GitError != "" {
		return "", config.Tools.GitProblem()
	}
	if config.Tools.Git != "" {
		return config.Tools.Git, nil
	}
	path, err := exec.LookPath("git")
	if errors.Is(err, exec.ErrNotFound) {
		if refreshErr := refreshPath(installedGitPaths()); refreshErr != nil {
			return "", errors.Join(err, refreshErr)
		}
		path, err = exec.LookPath("git")
	}
	if err != nil {
		return "", lang.Errorf("Git을 설치하세요.\n\nwinget install --id Git.Git -e --source winget\n\nhttps://git-scm.com/download/win\n\n설치가 끝나면 자동으로 시작합니다. 확인: 지금 다시 확인, 취소: 시작 중단.\nfind git executable: %w", err)
	}
	return directGitPath(path), nil
}

func refreshPath(values []string) error {
	current := os.Getenv("PATH")
	dirs := filepath.SplitList(current)
	for _, value := range values {
		for _, dir := range filepath.SplitList(value) {
			if dir == "" || pathListed(dirs, dir) {
				continue
			}
			dirs = append(dirs, dir)
			if current != "" {
				current += string(os.PathListSeparator)
			}
			current += dir
		}
	}
	if current == os.Getenv("PATH") {
		return nil
	}
	return os.Setenv("PATH", current)
}

func pathListed(dirs []string, dir string) bool {
	for _, existing := range dirs {
		if strings.EqualFold(filepath.Clean(existing), filepath.Clean(dir)) {
			return true
		}
	}
	return false
}

func directGitPath(path string) string {
	if !strings.EqualFold(filepath.Base(path), "git.exe") || !strings.EqualFold(filepath.Base(filepath.Dir(path)), "cmd") {
		return path
	}
	direct := filepath.Join(filepath.Dir(filepath.Dir(path)), "mingw64", "bin", "git.exe")
	if info, err := os.Stat(direct); err == nil && !info.IsDir() {
		return direct
	}
	return path
}

func physicalPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for range 40 {
		// A link part is replaced before EvalSymlinks runs: on Windows a junction
		// below the resolved directory makes EvalSymlinks fail outright.
		next, changed, err := replaceLinkPart(path)
		if err != nil {
			return "", err
		}
		if !changed {
			next, err = filepath.EvalSymlinks(path)
			if err != nil {
				return "", err
			}
			changed = next != path
		}
		path = next
		if !changed {
			return path, nil
		}
	}
	return "", lang.Errorf("too many directory links in project path")
}

func replaceLinkPart(path string) (string, bool, error) {
	for part := path; ; part = filepath.Dir(part) {
		info, err := os.Lstat(part)
		if err != nil {
			return "", false, err
		}
		if info.Mode()&os.ModeIrregular != 0 {
			target, err := os.Readlink(part)
			if err != nil {
				return "", false, err
			}
			rest, err := filepath.Rel(part, path)
			if err != nil {
				return "", false, err
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(part), target)
			}
			return filepath.Join(target, rest), true, nil
		}
		if filepath.Dir(part) == part {
			return path, false, nil
		}
	}
}

// diskPath gives the name that the disk has for a path, and whether that is the only one. A drive may stand for a folder of
// another, and a share for one of this PC.
func diskPath(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	name := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &name[0], uint32(len(name)), 0)
	if err != nil || int(n) >= len(name) {
		return "", false
	}
	path = windows.UTF16ToString(name[:n])
	if share, ok := strings.CutPrefix(path, `\\?\UNC\`); ok {
		return `\\` + share, false
	}
	return strings.TrimPrefix(path, `\\?\`), true
}
