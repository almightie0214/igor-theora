package sandbox

import (
	"path"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Shell is a shell this computer has for a person's terminal.
type Shell struct {
	ID   string // what a setting and a request call it
	path string
	args []string
	env  []string // over the console's own
	// opaque: what it runs is outside this system, so nobody can tell whether it does.
	opaque bool
}

const wslShell = "wsl:"

// ShellTitle is how a shell is offered, also one this computer no longer has.
func ShellTitle(id string, l lang.Language) string {
	if distribution, ok := strings.CutPrefix(id, wslShell); ok {
		return "WSL · " + distribution
	}
	if id == "cmd" {
		return l.Say("명령 프롬프트")
	}
	if name := map[string]string{"pwsh": "PowerShell 7", "powershell": "Windows PowerShell", "bash": "Git Bash"}[id]; name != "" {
		return name
	}
	return id
}

// tab is how a tab with the shell is first named.
func (s Shell) tab() string { return path.Base(strings.TrimPrefix(s.ID, wslShell)) }
