package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Shells lists the shells this computer has, the first of them for a person who chose none.
// It looks at files and the registry and starts nothing.
func Shells() []Shell {
	var shells []Shell
	add := func(s Shell) {
		if info, err := os.Stat(s.path); err == nil && !info.IsDir() {
			shells = append(shells, s)
		}
	}
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if found, err := exec.LookPath("pwsh.exe"); err == nil {
		// One from the Store is an alias, which only a start can follow.
		shells = append(shells, Shell{ID: "pwsh", path: found, args: []string{"-NoLogo", "-NoExit", "-Command", powershellMarks}})
	}
	add(Shell{ID: "powershell", path: filepath.Join(system, `WindowsPowerShell\v1.0\powershell.exe`), args: []string{"-NoLogo", "-NoExit", "-Command", powershellMarks}})
	add(Shell{ID: "cmd", path: filepath.Join(system, "cmd.exe")})
	if dir := gitFolder(); dir != "" {
		// bin\bash.exe only starts this one and stays beside it.
		add(Shell{ID: "bash", path: filepath.Join(dir, `usr\bin\bash.exe`), args: []string{"--login", "-i"}, env: append([]string{"MSYSTEM=MINGW64", "CHERE_INVOKING=1"}, bashMarks...)})
	}
	for _, name := range distributions() {
		add(Shell{ID: wslShell + name, path: filepath.Join(system, "wsl.exe"), args: []string{"-d", name}, opaque: true})
	}
	return shells
}

func gitFolder() string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if key, err := registry.OpenKey(root, `SOFTWARE\GitForWindows`, registry.QUERY_VALUE); err == nil {
			dir, _, err := key.GetStringValue("InstallPath")
			key.Close()
			if err == nil {
				return dir
			}
		}
	}
	return ""
}

// distributions names the installed WSL distributions a person can work in.
func distributions() []string {
	list, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer list.Close()
	ids, _ := list.ReadSubKeyNames(-1)
	var names []string
	for _, id := range ids {
		key, err := registry.OpenKey(list, id, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, err := key.GetStringValue("DistributionName")
		state, _, stateErr := key.GetIntegerValue("State")
		key.Close()
		const installed = 1
		// Container programs keep their engines in distributions of their own.
		if err == nil && stateErr == nil && state == installed && !strings.HasPrefix(name, "docker-desktop") && !strings.HasPrefix(name, "rancher-desktop") {
			names = append(names, name)
		}
	}
	return names
}
