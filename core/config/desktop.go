package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Desktop is what the Windows app keeps of its window and how it is closed and called.
type Desktop struct {
	X, Y, Width, Height    int
	Maximised, QuitOnClose bool
	// Empty for the usual key, or off.
	Hotkey      string
	VoiceHotkey string
	// How large the window shows the console; 0 for the size it has by itself.
	Zoom float64
}

func DesktopPath(home string) string { return filepath.Join(home, "config", "desktop.json") }

func ReadDesktop(home string) (Desktop, error) {
	var d Desktop
	_, err := fileio.ReadJSON(DesktopPath(home), &d, true)
	if errors.Is(err, os.ErrNotExist) {
		return Desktop{}, nil
	}
	if err != nil {
		return Desktop{}, err
	}
	return d, nil
}
