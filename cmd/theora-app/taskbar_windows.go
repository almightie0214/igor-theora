package main

import (
	"encoding/base64"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// showWaiting puts how many conversations wait for the person on the window's button in the taskbar. The page draws
// the number; 0 comes without a picture and takes it away.
func (d *desktop) showWaiting(raw string) {
	number, encoded, _ := strings.Cut(raw, " ")
	count, err := strconv.Atoi(number)
	if err != nil {
		return
	}
	picture, err := base64.StdEncoding.DecodeString(encoded)
	if err == nil {
		label, w := d.language().Say("확인 필요 %d개", count), d.window
		err = application.InvokeSyncWithError(func() error { return overlay(w32.HWND(w.NativeWindow()), picture, label) })
	}
	// The report waits for the person too and changes the number, so only the first of a row is told.
	if err != nil && !d.badgeFailed {
		d.report(lang.Errorf("작업 표시줄에 확인할 수를 붙이지 못했습니다 · %w", err))
	}
	d.badgeFailed = err != nil
}

func overlay(window w32.HWND, picture []byte, label string) error {
	taskbar, err := w32.NewTaskbarList3()
	if err != nil {
		return err
	}
	defer taskbar.Release()
	if len(picture) == 0 {
		return taskbar.SetOverlayIcon(window, 0, nil)
	}
	icon, err := w32.CreateSmallHIconFromImage(picture)
	if err != nil {
		return err
	}
	defer w32.DestroyIcon(icon)
	text, err := windows.UTF16PtrFromString(label)
	if err != nil {
		return err
	}
	return taskbar.SetOverlayIcon(window, icon, text)
}
