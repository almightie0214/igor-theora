package desktop

import (
	"slices"
	"strings"
)

// What a program can do decides how far the model may go in it. One that takes commands would let it do what the sandbox and the rules
// for its shell keep it from, and Theora itself has the cards that let it do things.
var reaches = map[Reach][]string{
	None: {
		"theora", "theora-app", "theora-worker",
		"windowsterminal", "openconsole", "conhost", "cmd", "powershell", "pwsh", "powershell_ise", "wsl", "wslhost", "bash", "mintty", "git-bash", "putty", "kitty",
		"wezterm-gui", "alacritty", "conemu", "conemu64", "tabby", "hyper", "warp", "rio", "ghostty", "mobaxterm", "termius", "xshell", "securecrt", "fluentterminal.app",
		// These start programs too: the Start menu and what Windows shows of itself.
		"searchhost", "searchapp", "startmenuexperiencehost", "shellexperiencehost", "powertoys.powerlauncher", "powertoys.cmdpal.ui", "flow.launcher", "everything",
	},
	Words: {"chrome", "msedge", "brave", "firefox", "opera", "opera_gx", "vivaldi", "arc", "zen", "whale", "librewolf", "waterfox", "chromium", "thorium", "iexplore", "comet", "dia", "duckduckgo", "tor"},
	See:   {"rustdesk", "mstsc", "msrdc", "windows365", "teamviewer", "anydesk", "parsecd", "vmconnect", "vmware", "vmware-view", "vmplayer", "virtualboxvm", "vncviewer", "tvnviewer", "remotehelp", "quickassist", "splashtop"},
	Press: {
		"explorer",
		"code", "code - insiders", "vscodium", "cursor", "windsurf", "antigravity", "kiro", "trae", "positron", "zed", "devenv", "sublime_text", "eclipse", "studio64",
		"idea64", "pycharm64", "webstorm64", "goland64", "clion64", "rider64", "phpstorm64", "rubymine64", "datagrip64", "rustrover64", "dataspell64", "fleet",
		"claude", "chatgpt", "codex", // They run commands for whoever writes to them.
	},
}

func reachOf(app, class string) Reach {
	name := strings.TrimSuffix(app, ".exe")
	if name == "explorer" && class != "CabinetWClass" && class != "#32768" { // the desktop, the taskbar and the window that runs commands
		return None
	}
	if slices.Contains([]string{"ConsoleWindowClass", "CASCADIA_HOSTING_WINDOW_CLASS", "PseudoConsoleWindow", "mintty", "PuTTY"}, class) {
		return None
	}
	for reach, names := range reaches {
		if slices.Contains(names, name) {
			return reach
		}
	}
	return Write
}
