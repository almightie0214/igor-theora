package sandbox

import (
	"encoding/binary"
	"fmt"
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
	"TEMP": "temp", "TMP": "temp",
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

func networkHint(output string) string {
	s := strings.ToLower(output)
	switch {
	case strings.Contains(s, "sec_e_no_credentials"):
		return "Windows sandbox: Schannel HTTPS cannot acquire credentials in the sandbox."
	case strings.Contains(s, "econnrefused"), strings.Contains(s, "connection refused"), strings.Contains(s, "wsaeacces"), strings.Contains(s, "connect eacces"), strings.Contains(s, "network is unreachable"), strings.Contains(s, "enetunreach"), strings.Contains(s, "forbidden by its access permissions"), strings.Contains(s, "actively refused it"):
		return "Windows sandbox: direct TCP, external DNS and SSH connections cannot use the sandbox HTTP proxy."
	}
	return ""
}
