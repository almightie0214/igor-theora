package sandbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// ShellName is the interpreter used for worker commands.
const ShellName = "cmd.exe"

var statePaths = map[string]string{
	"USERPROFILE": ".", "HOME": ".", "APPDATA": filepath.Join("AppData", "Roaming"), "LOCALAPPDATA": filepath.Join("AppData", "Local"),
}

func systemShell() (string, error) {
	dir, err := windows.GetSystemDirectory()
	return filepath.Join(dir, ShellName), err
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
	if strings.ContainsAny(line, "\r\n") {
		return nil, errors.New("cmd.exe command must be a single line; pass multi-line scripts via stdin (e.g. command \"python -\" with stdin)")
	}
	shell, err := systemShell()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(shell)
	// /s strips the outer pair; MSVCRT quoting would change the shell source.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /v:off /s /c "` + line + `"`}
	return cmd, nil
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
		return "", fmt.Errorf("폴더 소유자와 실행 계정이 다름 (소유자 %s · 실행 계정 %s): %w", owner, user.User.Sid, os.ErrPermission)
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
