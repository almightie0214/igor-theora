package main

import (
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

func voiceHotkeyOf(p config.Desktop) string {
	switch p.VoiceHotkey {
	case "":
		return "Ctrl+Alt+V"
	case "off":
		return ""
	}
	return p.VoiceHotkey
}

func (d *desktop) startVoiceHotkey() {
	key := voiceHotkeyOf(d.settings)
	if err := d.bindVoiceHotkey(key); err != nil {
		d.voiceHotkeyError = err.Error()
		d.report(err)
	}
}

func (d *desktop) changeVoiceHotkey(key string) {
	if key != "off" && !hotkeys.MatchString(key) {
		return
	}
	p := d.settings
	p.VoiceHotkey = key
	if err := d.bindVoiceHotkey(voiceHotkeyOf(p)); err != nil {
		d.voiceHotkeyError = err.Error()
	} else {
		d.voiceHotkeyError = ""
		d.save(p)
	}
	d.render()
}

func (d *desktop) bindVoiceHotkey(key string) error {
	if key != "" && (key == hotkeyOf(d.settings) || key == d.hotkey) {
		return lang.Errorf("이미 다른 전역 단축키에 지정된 키입니다")
	}
	old := d.voiceHotkey
	if key == old {
		return nil
	}
	if key != "" {
		if err := d.app.GlobalShortcut.Register(key, func() {
			d.post(func() {
				d.voiceToggle = true
				d.open()
				d.dispatchVoiceToggle()
			})
		}); err != nil {
			return lang.Errorf("%s 키는 다른 프로그램이 쓰고 있습니다", key)
		}
	}
	d.voiceHotkey = key
	if old != "" {
		if err := d.app.GlobalShortcut.Unregister(old); err != nil {
			d.report(err)
		}
	}
	return nil
}

func (d *desktop) dispatchVoiceToggle() {
	if !d.voiceToggle || !d.loaded || d.window == nil {
		return
	}
	d.voiceToggle = false
	d.script("requestAnimationFrame(() => {if(window.theoraVoiceReady) window.dispatchEvent(new Event('theora-voice-toggle')); else window.theoraVoiceTogglePending = true})")
}
