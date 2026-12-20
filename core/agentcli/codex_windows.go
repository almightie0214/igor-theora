package agentcli

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// npm installs a .cmd shim. Only the fixed Codex subcommands enter cmd.exe;
// the resolved path expands inside quotes and no prompt is a shell argument.
func codexLauncher(cmd *exec.Cmd) *exec.Cmd {
	if cmd.Err != nil || !strings.EqualFold(filepath.Ext(cmd.Path), ".cmd") {
		return cmd
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		cmd.Err = err
		return cmd
	}
	shell := exec.Command(filepath.Join(dir, "cmd.exe"))
	shell.Env = append(shell.Environ(), "THEORA_CODEX_SHIM="+cmd.Path)
	shell.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /v:off /s /c ""%THEORA_CODEX_SHIM%" ` + strings.Join(cmd.Args[1:], " ") + `"`}
	return shell
}
