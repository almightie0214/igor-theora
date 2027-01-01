package theora

import (
	"context"
	"errors"
	"net/http"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/speech"
)

func (a *consoleAPI) voiceManagedRoutes(mux *http.ServeMux) {
	for path, fn := range map[string]endpoint{
		"GET /api/voice/engine":          a.voiceEngineStatus,
		"POST /api/voice/engine/install": a.installVoiceEngine,
		"POST /api/voice/engine/cancel":  a.cancelVoiceEngine,
		"POST /api/voice/engine/start":   a.startVoiceEngine,
		"POST /api/voice/engine/stop":    a.stopVoiceEngine,
		"DELETE /api/voice/engine":       a.uninstallVoiceEngine,
		"POST /api/voice/ready":          a.readyVoice,
	} {
		mux.HandleFunc(path, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) voiceEngineStatus(r *http.Request) (any, error) {
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	return a.voiceEngine.Status(c.Voice, c.Language), nil
}

func (a *consoleAPI) installVoiceEngine(r *http.Request) (any, error) {
	var b struct {
		Model       string `json:"model"`
		Accelerator string `json:"accelerator"`
	}
	if err := decodeOptional(r, &b, 64<<10); err != nil {
		return nil, err
	}
	a.voiceEngineMu.Lock()
	defer a.voiceEngineMu.Unlock()
	a.consoleSettingsMu.Lock()
	defer a.consoleSettingsMu.Unlock()
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	first := !a.voiceEngine.Status(c.Voice, c.Language).Installed
	if err := a.voiceEngine.Install(b.Model, b.Accelerator, c.Voice, c.Language); err != nil {
		return nil, &apiError{409, err}
	}
	// Who sets voice up hears the answers too. The line of the voice tells why it did not come.
	if s := a.speaker.Status(c.Voice); first && s.Supported && !s.Installed && !s.Installing && s.Voice != config.DeviceVoice {
		_ = a.speaker.Install()
	}
	c.Voice.Source, c.Voice.ManagedModel = "managed", ""
	if err := config.SaveConsole(a.home, c); err != nil {
		return nil, errors.Join(err, a.voiceEngine.Cancel())
	}
	a.settingsChanged()
	return a.voiceEngine.Status(c.Voice, c.Language), nil
}

func (a *consoleAPI) cancelVoiceEngine(r *http.Request) (any, error) {
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	first := !a.voiceEngine.Status(c.Voice, c.Language).Installed
	err = a.voiceEngine.Cancel()
	if first { // the voice came along
		err = errors.Join(err, a.speaker.Cancel())
	}
	if err != nil {
		return nil, err
	}
	return a.voiceEngineStatus(r)
}

func (a *consoleAPI) startVoiceEngine(r *http.Request) (any, error) {
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	if _, err := a.voiceEngine.Ready(r.Context(), c.Voice, c.Language); err != nil {
		return nil, &apiError{409, err}
	}
	return a.voiceEngineStatus(r)
}

func (a *consoleAPI) stopVoiceEngine(r *http.Request) (any, error) {
	if err := a.voiceEngine.Stop(); err != nil {
		return nil, err
	}
	return a.voiceEngineStatus(r)
}

func (a *consoleAPI) uninstallVoiceEngine(r *http.Request) (any, error) {
	a.voiceEngineMu.Lock()
	defer a.voiceEngineMu.Unlock()
	if err := a.voiceEngine.Uninstall(); err != nil {
		return nil, &apiError{409, err}
	}
	a.consoleSettingsMu.Lock()
	defer a.consoleSettingsMu.Unlock()
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	c.Voice.ManagedModel = ""
	// Keep an explicitly managed source so a retained custom URL cannot become active accidentally.
	if err := config.SaveConsole(a.home, c); err != nil {
		return nil, err
	}
	a.settingsChanged()
	return a.voiceEngine.Status(c.Voice, c.Language), nil
}

func customVoice(c config.VoiceSettings) bool {
	return c.Source == "custom" || c.Source == "" && c.URL != ""
}

func (a *consoleAPI) speechConfig(ctx context.Context, cfg config.VoiceSettings, language lang.Language) (config.VoiceSettings, error) {
	if customVoice(cfg) {
		return cfg, nil
	}
	address, err := a.voiceEngine.Ready(ctx, cfg, language)
	cfg.URL = address
	cfg.Model = ""
	return cfg, err
}

func (a *consoleAPI) readyVoice(r *http.Request) (any, error) {
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	cfg, err := a.speechConfig(r.Context(), c.Voice, c.Language)
	if err == nil && customVoice(c.Voice) {
		err = speech.Probe(r.Context(), cfg.URL)
	}
	if err != nil {
		return nil, &apiError{409, err}
	}
	return map[string]bool{"ok": true}, nil
}

func (a *consoleAPI) checkManagedVoice(console config.Console, c *check) error {
	status := a.voiceEngine.Status(console.Voice, console.Language)
	c.Value = lang.Say("설정 안 함")
	if status.Installed {
		c.Value = lang.Say("설치됨 (자동 시작)")
	}
	if status.Running {
		c.Value = lang.Say("실행 중")
	}
	if status.LanguageMismatch {
		return lang.Errorf("현재 언어에는 다국어 음성 모델이 필요합니다")
	}
	if status.LastError != "" {
		c.Problem = status.LastError
	}
	return nil
}
