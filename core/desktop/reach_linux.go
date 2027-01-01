package desktop

import (
	"slices"
	"strconv"
	"strings"
)

// What a program can do decides how far the model may go in it. One that takes commands would let it do what the sandbox and the rules
// for its shell keep it from, and Theora itself has the cards that let it do things.
var reaches = map[Reach][]string{
	None: {
		"theora", "theora-worker",
		"gnome-terminal", "gnome-terminal-server", "gnome-console", "kgx", "ptyxis", "ptyxis-agent", "konsole", "yakuake", "xterm", "uxterm", "urxvt", "rxvt", "st",
		"xfce4-terminal", "mate-terminal", "lxterminal", "qterminal", "deepin-terminal", "terminator", "tilix", "guake", "tilda", "terminology", "cool-retro-term", "blackbox",
		"kitty", "alacritty", "wezterm", "wezterm-gui", "foot", "footclient", "ghostty", "rio", "warp", "warp-terminal", "tabby", "hyper", "contour", "putty", "termius", "waveterm",
		// These start programs too, or change the system.
		"gnome-shell", "plasmashell", "krunner", "rofi", "wofi", "ulauncher", "albert", "synapse", "xfce4-appfinder", "xfrun4", "gmrun", "dmenu",
		"polkit-gnome-authentication-agent-1", "polkit-kde-authentication-agent-1",
	},
	Words: {
		"chrome", "google-chrome", "chromium", "chromium-browser", "msedge", "microsoft-edge", "brave", "brave-browser", "firefox", "firefox-bin", "firefox-esr", "opera", "vivaldi", "vivaldi-bin",
		"zen", "zen-bin", "librewolf", "waterfox", "thorium", "epiphany", "falkon", "konqueror", "midori", "qutebrowser", "tor-browser", "navigator", "whale", "naver-whale",
	},
	See: {"rustdesk", "remmina", "teamviewer", "anydesk", "parsecd", "vmware", "vmplayer", "virtualboxvm", "virtualbox machine", "vncviewer", "tigervnc", "krdc", "gnome-connections", "virt-manager", "virt-viewer", "remote-viewer", "gnome-boxes", "xfreerdp", "wlfreerdp", "sdl-freerdp"},
	Press: {
		"nautilus", "org.gnome.nautilus", "dolphin", "nemo", "thunar", "caja", "pcmanfm", "pcmanfm-qt", "krusader", "doublecmd",
		"code", "code-oss", "code-insiders", "codium", "vscodium", "cursor", "windsurf", "antigravity", "kiro", "trae", "positron", "zed", "zed-editor", "zeditor", "dev.zed.zed", "sublime_text", "eclipse", "kate", "kdevelop", "gnome-builder", "geany", "emacs", "gvim",
		"claude", "claude-desktop", "chatgpt", "codex", // They run commands for whoever writes to them.
	},
}

func reachOf(app string) Reach {
	if strings.HasPrefix(app, "jetbrains-") {
		return Press
	}
	short := app[strings.LastIndexByte(app, '.')+1:] // of a name such as org.kde.konsole
	for _, reach := range []Reach{None, Words, See, Press} {
		if slices.Contains(reaches[reach], app) || slices.Contains(reaches[reach], short) {
			return reach
		}
	}
	return Write
}

// runsOthers tells of a program that is not known by its own name, as it runs what others wrote.
func runsOthers(app string) bool {
	return slices.ContainsFunc([]string{"python", "perl", "ruby", "node", "electron", "java", "gjs", "mono", "wine", "bwrap"}, func(name string) bool { return strings.HasPrefix(app, name) })
}

func itoa(n int) string { return strconv.Itoa(n) }
