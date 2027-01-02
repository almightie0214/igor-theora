package main

import (
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// The addresses other programs can open: a conversation or a Task, and a message in it. What follows a question mark
// is dropped, so no words from outside reach the message box.
var place = regexp.MustCompile(`^(?i:theora):/(/(?:c/C|task/T)-[0-9]+)(?:\?[^#]*)?(#item-[0-9]+)?$`)

// called tells whether Windows started the app for a theora: address, and what to open. Nothing opens for another
// address. Flags are not read then: a quote in the address could have put some behind it.
func called(args []string) (path string, ok bool) {
	if len(args) == 0 || !strings.HasPrefix(strings.ToLower(args[0]), "theora:") {
		return "", false
	}
	if at := place.FindStringSubmatch(args[0]); at != nil && len(args) == 1 {
		path = at[1] + at[2]
	}
	return path, true
}

// again takes the call when the app was already there.
func (d *desktop) again(args []string) {
	if path, _ := called(args); path != "" {
		d.target = path
	}
	// A setup that could not end the app calls it too, to tell why.
	if d.update != nil && d.update.Step == "start" && !d.closing.Load() {
		d.setupFailed()
		if d.update.away && d.update.Step == "" {
			return // The person reads why where they asked for it.
		}
	}
	d.open()
}

// newChat is what the key opens: an empty conversation in a tab of its own.
const newChat = "/"

var hotkeys = regexp.MustCompile(`^(?:Ctrl\+Alt\+Shift|Ctrl\+Alt|Ctrl\+Shift|Alt\+Shift)\+(?:[A-Z0-9]|F[1-9]|F1[0-2])$`)

// hotkeyOf is the key that opens a new conversation from any program, empty when the person turned it off.
func hotkeyOf(p config.Desktop) string {
	switch p.Hotkey {
	case "":
		return "Ctrl+Alt+T"
	case "off":
		return ""
	}
	return p.Hotkey
}

// startHotkey tells when the key does nothing, for the person would press it in vain.
func (d *desktop) startHotkey() {
	key := hotkeyOf(d.settings)
	if d.bindHotkey(key) != nil {
		d.hotkeyTaken(key)
		d.report(lang.Errorf("%s 키를 다른 프로그램이 쓰고 있어 어디서나 새 대화를 열 수 없습니다. 도움말의 단축키 목록에서 바꾸거나 끄세요.", key))
	}
}

func (d *desktop) changeHotkey(key string) {
	if key != "off" && !hotkeys.MatchString(key) {
		return
	}
	p := d.settings
	p.Hotkey = key
	if hotkeyOf(p) != "" && hotkeyOf(p) == voiceHotkeyOf(p) {
		d.hotkeyError = lang.Say("이미 다른 전역 단축키에 지정된 키입니다")
		d.render()
		return
	}
	if d.bindHotkey(hotkeyOf(p)) != nil {
		d.hotkeyTaken(key)
	} else {
		d.hotkeyError = ""
		d.save(p)
	}
	d.render()
}

func (d *desktop) hotkeyTaken(key string) {
	d.hotkeyError = lang.Say("%s 키는 다른 프로그램이 쓰고 있습니다", key)
}

// bindHotkey takes the new key before it lets the old one go, so a key that is taken leaves things as they were.
func (d *desktop) bindHotkey(key string) error {
	if key != "" && key == d.voiceHotkey {
		return lang.Errorf("이미 다른 전역 단축키에 지정된 키입니다")
	}
	old := d.hotkey
	if key == old {
		return nil
	}
	if key != "" {
		if err := d.app.GlobalShortcut.Register(key, func() { d.post(func() { d.target = newChat; d.open() }) }); err != nil {
			return err
		}
	}
	d.hotkey = key
	if old != "" {
		if err := d.app.GlobalShortcut.Unregister(old); err != nil {
			d.report(err)
		}
	}
	return nil
}
