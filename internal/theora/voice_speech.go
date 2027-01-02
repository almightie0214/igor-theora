package theora

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/speech"
)

func (a *consoleAPI) voiceSpeechRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/voice/preview", a.previewVoice)
	mux.HandleFunc("POST /api/voice/transcribe", a.jsonHandler(a.transcribeVoice))
	mux.HandleFunc("POST /api/voice/test", a.jsonHandler(a.testVoice))
}

func (a *consoleAPI) transcribeVoice(r *http.Request) (any, error) {
	console, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, &apiError{http.StatusConflict, lang.Errorf("화면 설정을 읽지 못했습니다: %w", err)}
	}
	filename, contentType, audio, err := readUploadedAudio(r)
	if err != nil {
		return nil, err
	}
	var text string
	if customVoice(console.Voice) {
		text, err = speech.Transcribe(r.Context(), a.transport, console.Voice, console.Language, filename, contentType, audio)
	} else {
		text, err = a.voiceEngine.Transcribe(r.Context(), console.Voice, console.Language, audio)
	}
	if err != nil {
		return nil, &apiError{http.StatusBadGateway, err}
	}
	return map[string]string{"text": text}, nil
}

func (a *consoleAPI) testVoice(r *http.Request) (any, error) {
	console, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, &apiError{http.StatusConflict, lang.Errorf("화면 설정을 읽지 못했습니다: %w", err)}
	}
	cfg := console.Voice
	if r.Body != nil {
		var body struct {
			URL      *string `json:"url"`
			Model    *string `json:"model"`
			Language *string `json:"language"`
		}
		if err := decodeOptional(r, &body, 64<<10); err != nil {
			return nil, err
		}
		if body.URL != nil {
			cfg.URL = *body.URL
			cfg.Source = "custom"
		}
		if body.Model != nil {
			cfg.Model = *body.Model
		}
		if body.Language != nil {
			cfg.Language = *body.Language
		}
	}
	if _, err := config.ValidateVoiceURL(cfg.URL); err != nil {
		return nil, &apiError{http.StatusBadRequest, err}
	}
	if customVoice(cfg) {
		err = speech.Test(r.Context(), a.transport, cfg, console.Language)
	} else {
		err = a.voiceEngine.Test(r.Context(), cfg, console.Language)
	}
	if err != nil {
		return nil, &apiError{http.StatusBadGateway, err}
	}
	return map[string]bool{"ok": true}, nil
}

func decodeOptional(r *http.Request, v any, maxBytes int64) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return &apiError{http.StatusBadRequest, lang.Errorf("요청 본문 오류: %w", err)}
	}
	if int64(len(raw)) > maxBytes {
		return &apiError{http.StatusBadRequest, lang.Errorf("요청 본문이 너무 큽니다")}
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	r.Body = io.NopCloser(strings.NewReader(string(raw)))
	return decode(r, v, maxBytes)
}

func readUploadedAudio(r *http.Request) (filename, contentType string, audio []byte, err error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		return readMultipartAudio(r)
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, speech.MaxAudioBytes+1))
	if err != nil {
		return "", "", nil, &apiError{http.StatusBadRequest, lang.Errorf("음성 데이터를 읽지 못했습니다: %w", err)}
	}
	if len(data) == 0 {
		return "", "", nil, &apiError{http.StatusBadRequest, lang.Errorf("녹음된 음성이 비어 있습니다")}
	}
	if len(data) > speech.MaxAudioBytes {
		return "", "", nil, &apiError{http.StatusRequestEntityTooLarge, lang.Errorf("음성 데이터가 너무 큽니다 (최대 25 MiB)")}
	}
	return "voice.webm", mediaType, data, nil
}

func readMultipartAudio(r *http.Request) (filename, contentType string, audio []byte, err error) {
	r.Body = http.MaxBytesReader(nil, r.Body, speech.MaxAudioBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return "", "", nil, &apiError{400, lang.Errorf("음성 업로드 형식이 올바르지 않습니다: %w", err)}
	}
	for {
		part, nextErr := reader.NextPart()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return "", "", nil, audioUploadError(nextErr)
		}
		data, readErr := io.ReadAll(io.LimitReader(part, speech.MaxAudioBytes+1))
		if readErr != nil {
			return "", "", nil, audioUploadError(readErr)
		}
		if len(data) > speech.MaxAudioBytes {
			return "", "", nil, &apiError{413, lang.Errorf("음성 데이터가 너무 큽니다 (최대 25 MiB)")}
		}
		if part.FormName() == "audio" || part.FormName() == "file" {
			filename, contentType, audio = part.FileName(), part.Header.Get("Content-Type"), data
		}
	}
	if len(audio) == 0 {
		return "", "", nil, &apiError{http.StatusBadRequest, lang.Errorf("녹음된 음성이 비어 있습니다")}
	}
	return filename, contentType, audio, nil
}

func audioUploadError(err error) error {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		return &apiError{413, lang.Errorf("음성 데이터가 너무 큽니다 (최대 25 MiB)")}
	}
	return &apiError{400, lang.Errorf("음성 데이터를 읽지 못했습니다: %w", err)}
}
