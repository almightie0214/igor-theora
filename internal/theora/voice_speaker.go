package theora

import (
	"cmp"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// The screen sends a sentence at a time. Longer ones come from a caller that reads whole texts.
const spokenLimit = 1000

func (a *consoleAPI) voiceSpeakerRoutes(mux *http.ServeMux) {
	for path, fn := range map[string]endpoint{
		"GET /api/voice/speaker":          a.speakerStatus,
		"POST /api/voice/speaker/install": a.installSpeaker,
		"POST /api/voice/speaker/cancel":  a.cancelSpeaker,
		"POST /api/voice/speaker/start":   a.startSpeaker,
		"DELETE /api/voice/speaker":       a.uninstallSpeaker,
	} {
		mux.HandleFunc(path, a.jsonHandler(fn))
	}
	mux.HandleFunc("POST /api/voice/speak", a.speak)
}

func (a *consoleAPI) speakerStatus(*http.Request) (any, error) {
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	return a.speaker.Status(c.Voice), nil
}

func (a *consoleAPI) installSpeaker(r *http.Request) (any, error) {
	if err := a.speaker.Install(); err != nil {
		return nil, &apiError{http.StatusConflict, err}
	}
	return a.speakerStatus(r)
}

func (a *consoleAPI) cancelSpeaker(r *http.Request) (any, error) {
	if err := a.speaker.Cancel(); err != nil {
		return nil, err
	}
	return a.speakerStatus(r)
}

func (a *consoleAPI) startSpeaker(r *http.Request) (any, error) {
	if err := a.speaker.Ready(); err != nil {
		return nil, &apiError{http.StatusConflict, err}
	}
	return a.speakerStatus(r)
}

func (a *consoleAPI) uninstallSpeaker(r *http.Request) (any, error) {
	if err := a.speaker.Uninstall(); err != nil {
		return nil, &apiError{http.StatusConflict, err}
	}
	return a.speakerStatus(r)
}

// speak answers with the sound of a sentence, or with nothing where the device has to read it: the model does not know
// the language.
func (a *consoleAPI) speak(w http.ResponseWriter, r *http.Request) {
	sound, err := a.spoken(r)
	if err != nil {
		a.respond(w, nil, err)
		return
	}
	if sound == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", strconv.Itoa(len(sound)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(sound) // whoever no longer listens has closed the connection
}

func (a *consoleAPI) spoken(r *http.Request) ([]byte, error) {
	var b struct {
		Text  string `json:"text"`
		Voice string `json:"voice"` // another than the chosen one, to try it
		Half  bool   `json:"half"`  // half the samples, for a device that reaches this PC over a network
	}
	if err := decode(r, &b, 64<<10); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(b.Text) > spokenLimit {
		return nil, &apiError{http.StatusBadRequest, lang.Errorf("요청 본문이 너무 큽니다")}
	}
	c, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, err
	}
	sound, err := a.speaker.Speak(r.Context(), b.Text, cmp.Or(b.Voice, c.Voice.Speaker, config.SpeakerVoices[0]), b.Half, c.Language)
	if err != nil {
		return nil, &apiError{http.StatusBadGateway, err}
	}
	return sound, nil
}
