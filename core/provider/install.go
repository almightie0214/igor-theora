package provider

import (
	"os/exec"
	"runtime"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Install is how an official program that is not on this PC is installed, as the screen shows it.
type Install struct {
	Command string `json:"command"`
	Docs    string `json:"docs"`
	// Windows has a person open PowerShell, and other systems a terminal.
	Windows bool `json:"windows"`
}

// installs are the official programs and the commands that install them, one place for both operating systems.
var installs = map[string]struct{ windows, linux, docs string }{
	"codex-cli":  {`irm https://chatgpt.com/codex/install.ps1 | iex`, `curl -fsSL https://chatgpt.com/codex/install.sh | sh`, "https://learn.chatgpt.com/docs/codex/cli"},
	"claude-cli": {`irm https://claude.ai/install.ps1 | iex`, `curl -fsSL https://claude.ai/install.sh | bash`, "https://code.claude.com/docs/en/setup"},
	"agy":        {`irm https://antigravity.google/cli/install.ps1 | iex`, `curl -fsSL https://antigravity.google/cli/install.sh | bash`, "https://antigravity.google/docs/getting-started/?tab=cli"},
	"grok-cli":   {`irm https://x.ai/cli/unified/install.ps1 | iex`, `curl -fsSL https://x.ai/cli/unified/install.sh | bash`, "https://docs.grok.com/build/overview"},
	"muse-cli":   {`irm https://dev.meta.ai/install.ps1 | iex`, `curl -fsSL https://dev.meta.ai/install.sh | bash`, "https://dev.meta.ai/docs/muse-code"},
}

// InstallInfo tells how to install an official program that this PC does not have. A custom agent and a provider
// without a program have nothing to install. It looks only at the PATH this process has.
func InstallInfo(p codex.Provider) (Install, bool) {
	if p.Command == "" || strings.HasPrefix(p.ID, "acp:") {
		return Install{}, false
	}
	if _, err := exec.LookPath(p.Command); err == nil {
		return Install{}, false
	}
	how, ok := installs[p.ID]
	if !ok {
		return Install{}, false
	}
	windows := runtime.GOOS == "windows"
	if windows {
		return Install{Command: how.windows, Docs: how.docs, Windows: true}, true
	}
	return Install{Command: how.linux, Docs: how.docs}, true
}
