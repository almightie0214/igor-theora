package desktop

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// extension runs in GNOME.
//
//go:embed gnome/extension.js gnome/metadata.json
var extension embed.FS

const extensionID = "theora@almightie0214.github.io"

// desktopOf names the desktop that keeps programs from each other's windows until the person lets Theora in.
func desktopOf() string {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return ""
	}
	for _, name := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		if name == "GNOME" || name == "KDE" {
			return name
		}
	}
	return ""
}

// linkFiles gives what the desktop is let to read so that Theora may work the windows, by where it goes.
func linkFiles() (map[string][]byte, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		data = filepath.Join(home, ".local", "share")
	}
	files := map[string][]byte{}
	if desktopOf() == "KDE" {
		program, err := os.Executable()
		if err != nil {
			return nil, err
		}
		quoted := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", "$", `\\$`, "%", "%%").Replace(program)
		files[filepath.Join(data, "applications", "theora-computer.desktop")] = []byte("[Desktop Entry]\nType=Application\nName=Theora\nNoDisplay=true\nExec=\"" + quoted + "\"\n" +
			"X-KDE-DBUS-Restricted-Interfaces=org.kde.KWin.ScreenShot2\nX-KDE-Wayland-Interfaces=org_kde_kwin_fake_input\n")
		return files, nil
	}
	return files, fs.WalkDir(extension, "gnome", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[filepath.Join(data, "gnome-shell", "extensions", extensionID, entry.Name())], err = extension.ReadFile(path)
		return err
	})
}

// linked tells whether the person let Theora in. What an older Theora left for that is brought up to date.
func linked() (bool, error) {
	files, err := linkFiles()
	if err != nil {
		return false, err
	}
	for path := range files {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return false, nil
		} else if err != nil {
			return false, err
		}
	}
	return true, writeLink(files)
}

func writeLink(files map[string][]byte) error {
	for path, text := range files {
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, text) {
			continue
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, text, 0o644)); err != nil {
			return err
		}
	}
	return nil
}

// Link tells of the desktop.
func (d *Desk) Link(ctx context.Context) Link {
	l := Link{Desktop: desktopOf()}
	if l.Desktop != "" {
		on, err := linked()
		if l.On = on; err != nil {
			l.Why = err.Error()
			return l
		}
	}
	if d.Works() && (l.On || l.Desktop == "") {
		if err := d.do(ctx, (*automation).open); err != nil {
			l.Why = err.Error()
		}
	}
	return l
}

// SetLink lets Theora in, or takes that back and what was left for it.
func (d *Desk) SetLink(ctx context.Context, on bool) error {
	desktop := desktopOf()
	if desktop == "" {
		return errors.ErrUnsupported
	}
	files, err := linkFiles()
	if err != nil {
		return err
	}
	if on {
		err = writeLink(files)
	} else {
		for path := range files {
			if gone := os.Remove(path); gone != nil && !errors.Is(gone, os.ErrNotExist) {
				err = errors.Join(err, gone)
			}
			if desktop == "GNOME" {
				defer os.Remove(filepath.Dir(path)) // It stays if the person put something there.
			}
		}
	}
	if err != nil || desktop == "KDE" {
		return err
	}
	return turnExtension(ctx, on)
}

// turnExtension writes in the settings of GNOME whether it runs the extension. The program for extensions does not take one that GNOME
// has not read yet.
func turnExtension(ctx context.Context, on bool) error {
	settings := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "gsettings", args...).CombinedOutput()
		if err != nil {
			return "", lang.Errorf("GNOME 설정을 바꾸지 못함: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	list, err := settings("get", "org.gnome.shell", "enabled-extensions")
	if err != nil {
		return err
	}
	var names []string
	for _, name := range strings.Split(strings.Trim(strings.TrimPrefix(list, "@as "), "[]"), ",") {
		if name = strings.TrimSpace(name); name != "" && strings.Trim(name, `'"`) != extensionID {
			names = append(names, name)
		}
	}
	if on {
		names = slices.Concat(names, []string{"'" + extensionID + "'"})
		if _, err := settings("set", "org.gnome.shell", "disable-user-extensions", "false"); err != nil {
			return err
		}
	}
	_, err = settings("set", "org.gnome.shell", "enabled-extensions", "["+strings.Join(names, ", ")+"]")
	return err
}
