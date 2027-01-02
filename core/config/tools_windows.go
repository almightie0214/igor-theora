package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/windows"
)

func DesktopID(home string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	return fmt.Sprintf("Theora.Desktop.%x", digest[:8])
}

func DesktopQuitPath(home string) string {
	return filepath.Join(home, "data", "desktop.quit")
}

// CleanDesktopQuit removes an abandoned endpoint and reports whether it is in use.
// Even older desktops hold a write handle for their entire lifetime. Deny write
// sharing on the delete handle itself: a new publisher must never lose its file.
func CleanDesktopQuit(home string) (bool, error) {
	path := DesktopQuitPath(home)
	name := windows.StringToUTF16Ptr(path)
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_DELETE
	// A standard caller may read an elevated desktop's file but not delete it.
	// Check for a writer before asking for delete access.
	for _, access := range []uint32{windows.GENERIC_READ, windows.DELETE} {
		flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
		if access == windows.DELETE {
			flags |= windows.FILE_FLAG_DELETE_ON_CLOSE
		}
		h, err := windows.CreateFile(name, access, share, nil, windows.OPEN_EXISTING, flags, 0)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if access == windows.GENERIC_READ && errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return true, nil
		}
		if err == nil {
			err = windows.CloseHandle(h)
		}
		if err != nil {
			return false, fmt.Errorf("%s · %w", path, err)
		}
	}
	return false, nil
}

// Set once at process entry, before starting workers or resolving Git.
var Tools ToolPaths

// Git for Windows launchers read bin, libexec, etc and usr beside cmd.
func ToolReadDir(dir string) string {
	if strings.EqualFold(filepath.Join(dir, "git.exe"), Tools.Git) && strings.EqualFold(filepath.Base(dir), "cmd") {
		return filepath.Dir(dir)
	}
	return dir
}

type ToolPaths struct {
	Node         string `json:"node"`
	Git          string `json:"git"`
	SRT          string `json:"srt"`
	GitError     string `json:"git_error,omitempty"`
	SandboxError string `json:"sandbox_error,omitempty"`
}

// GitProblem is why setup left no usable Git.
func (t ToolPaths) GitProblem() error {
	return lang.Errorf("Git을 사용할 수 없습니다. 설치 프로그램을 다시 실행하세요 · %s", t.GitError)
}

// Never derive an elevation target from the user's home, PATH or tools.json.
func AdminDir() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "Theora-"+user.User.Sid.String()), nil
}

func AdminProgram(name string) (string, error) {
	dir, err := AdminDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	for _, p := range []string{dir, path} {
		info, err := os.Lstat(p)
		if err != nil {
			return "", lang.Errorf("설치 프로그램을 다시 실행하고 관리자 단계를 승인하세요 · %w", err)
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", lang.Errorf("관리자 프로그램 경로가 연결입니다 · %s", p)
		}
	}
	return path, nil
}

func ConfigureTools(home string) error {
	path := filepath.Join(home, "config", "tools.json")
	_, err := fileio.ReadJSON(path, &Tools, true)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dirs := []string{}
	for _, tool := range []struct{ path, name string }{{Tools.Node, "node.exe"}, {Tools.Git, "git.exe"}, {Tools.SRT, "theora-srt.cmd"}} {
		if tool.path == "" {
			continue
		}
		if !filepath.IsAbs(tool.path) || !strings.EqualFold(filepath.Base(tool.path), tool.name) || strings.ContainsAny(tool.path, ";\r\n\"") {
			return lang.Errorf("%s · %s 절대 경로가 필요합니다", path, tool.name)
		}
		dirs = append(dirs, filepath.Dir(tool.path))
	}
	if len(dirs) == 0 {
		return nil
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !containsPath(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return os.Setenv("PATH", strings.Join(dirs, ";"))
}

func containsPath(dirs []string, dir string) bool {
	for _, d := range dirs {
		if strings.EqualFold(d, dir) {
			return true
		}
	}
	return false
}
