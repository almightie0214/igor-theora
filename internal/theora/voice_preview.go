package theora

import (
	"context"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/speech"
	"github.com/coder/websocket"
)

// One authenticated socket per utterance, only for the local recognizer. Each
// binary block gets one text snapshot; ending the socket never submits anything.
func (a *consoleAPI) previewVoice(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != consoleOrigin(r) {
		a.respond(w, nil, &apiError{403, lang.Errorf("허용되지 않은 요청 출처")})
		return
	}
	console, err := config.ReadConsole(a.home)
	if err != nil || customVoice(console.Voice) {
		http.Error(w, http.StatusText(409), 409)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(64 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	a.streamPreview(ctx, c, console)
}

func (a *consoleAPI) streamPreview(ctx context.Context, c *websocket.Conn, console config.Console) {
	var live *speech.Preview
	// The microphone stops at a minute, plus pre-roll and its last callback.
	for left := 62 * 32000; left > 0; {
		idle, done := context.WithTimeout(ctx, 10*time.Second)
		kind, pcm, err := c.Read(idle)
		done()
		if err != nil || kind != websocket.MessageBinary || len(pcm) < 1280 || len(pcm)%2 != 0 || len(pcm) > left {
			return
		}
		left -= len(pcm)
		if live == nil {
			live, err = a.voiceEngine.Preview(ctx, console.Voice, console.Language)
			if err != nil {
				return
			}
			defer live.Close()
		}
		text, err := live.Push(pcm)
		if err != nil {
			return
		}
		idle, done = context.WithTimeout(ctx, 10*time.Second)
		err = c.Write(idle, websocket.MessageText, []byte(text))
		done()
		if err != nil {
			return
		}
	}
}
