package main

import (
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/lang"
)

// pickFolder shows the Windows folder dialog over the console window and hands the chosen path,
// or an empty path when the person cancels, back to the page.
func (d *desktop) pickFolder(start string) {
	w, l := d.window, d.language()
	dialog := d.app.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).
		SetTitle(l.Say("프로젝트 폴더 열기")).SetButtonText(l.Say("폴더 선택")).AttachToWindow(w)
	if start != "" {
		dialog.SetDirectory(start)
	}
	go func() {
		path, err := dialog.PromptForSingleSelection()
		d.post(func() {
			if d.window != w {
				return
			}
			result := map[string]string{"path": path}
			if err != nil {
				result["error"] = l.Error(lang.Errorf("폴더 선택 창을 열 수 없습니다 · %w", err))
			}
			data, _ := json.Marshal(result)
			d.script(fmt.Sprintf("dispatchEvent(new CustomEvent('theora-folder',{detail:%s}))", data))
		})
	}()
}
