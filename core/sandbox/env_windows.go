package sandbox

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/windows"
)

// ShellName is the interpreter used for worker commands.
const ShellName = "bash"

var statePaths = map[string]string{
	"USERPROFILE": ".", "HOME": ".", "APPDATA": filepath.Join("AppData", "Roaming"), "LOCALAPPDATA": filepath.Join("AppData", "Local"),
}

func systemShell() (string, error) {
	dir, err := windows.GetSystemDirectory()
	return filepath.Join(dir, "cmd.exe"), err
}

func bashBesideGit(git string) string {
	for dir := filepath.Dir(git); ; {
		for _, rel := range []string{filepath.Join("bin", "bash.exe"), filepath.Join("usr", "bin", "bash.exe")} {
			candidate := filepath.Join(dir, rel)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func findBash() (string, error) {
	if config.Tools.Git != "" {
		if bash := bashBesideGit(config.Tools.Git); bash != "" {
			return bash, nil
		}
	}
	if git, err := exec.LookPath("git"); err == nil {
		if bash := bashBesideGit(git); bash != "" {
			return bash, nil
		}
	}
	if root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0); err == nil {
		if bash := bashBesideGit(filepath.Join(root, "Git", "cmd", "git.exe")); bash != "" {
			return bash, nil
		}
	}
	sysDir, _ := windows.GetSystemDirectory()
	if bash, err := exec.LookPath("bash.exe"); err == nil && (sysDir == "" || !strings.EqualFold(filepath.Dir(bash), sysDir)) {
		return bash, nil
	}
	return "", lang.Errorf("Git Bash(bash.exe)를 찾지 못함")
}

func childVariables(vars map[string]string) (map[string]string, error) {
	shell, err := systemShell()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(shell, "/d", "/u", "/c", "set")
	cmd.Env, _ = childEnv(vars, nil)
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("child environment probe: %w", err)
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	actual := map[string]string{}
	for line := range strings.SplitSeq(string(utf16.Decode(units)), "\r\n") {
		k, v, _ := strings.Cut(line, "=")
		actual[strings.ToUpper(k)] = v
	}
	return actual, nil
}

func shellCommand(line string) (*exec.Cmd, error) {
	bash, err := findBash()
	if err != nil {
		return nil, err
	}
	return exec.Command(bash, "-c", line), nil
}

func envKey(key string) string { return strings.ToUpper(key) }

var hostEnv = map[string]string{"NODEFAULTCURRENTDIRECTORYINEXEPATH": "1"}

func stateParentID(f *os.File) (string, error) {
	handle := windows.Handle(f.Fd())
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	if !owner.Equals(user.User.Sid) {
		return "", lang.Errorf("폴더 소유자와 실행 계정이 다름 (소유자 %s · 실행 계정 %s): %w", owner, user.User.Sid, os.ErrPermission)
	}
	var id windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &id); err != nil {
		return "", err
	}
	if id.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || id.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return "", windows.ERROR_DIRECTORY
	}
	return fmt.Sprintf("%d:%d", id.VolumeSerialNumber, uint64(id.FileIndexHigh)<<32|uint64(id.FileIndexLow)), nil
}
