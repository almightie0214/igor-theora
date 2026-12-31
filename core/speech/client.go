// Package speech connects Theora to a local OpenAI-compatible speech-to-text HTTP server.
package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// MaxAudioBytes caps one utterance upload held in memory before forwarding to the local speech server.
const MaxAudioBytes = 25 << 20

// Endpoint resolves the transcription endpoint from a configured base URL.
func Endpoint(rawURL string) (string, error) {
	base, err := config.ValidateVoiceURL(rawURL)
	if err != nil {
		return "", err
	}
	if base == "" {
		return "", lang.Errorf("로컬 음성 서버 주소가 설정되지 않았습니다")
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", lang.Errorf("음성 서버 주소 형식이 올바르지 않습니다")
	}
	path := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(path, "/audio/transcriptions"), strings.HasSuffix(path, "/inference"):
	case strings.HasSuffix(path, "/v1"):
		u.Path = path + "/audio/transcriptions"
	default:
		u.Path = path + "/v1/audio/transcriptions"
	}
	return u.String(), nil
}

// IsLoopback reports whether a validated speech server address points to this computer.
func IsLoopback(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Transcribe forwards audio bytes to the configured speech server without writing them to disk.
func Transcribe(ctx context.Context, client *http.Client, cfg config.VoiceSettings, fallbackLang lang.Language, filename, contentType string, audio []byte) (string, error) {
	return transcribe(ctx, client, cfg, fallbackLang, filename, contentType, audio, true)
}

func transcribe(ctx context.Context, client *http.Client, cfg config.VoiceSettings, fallbackLang lang.Language, filename, contentType string, audio []byte, vocabulary bool) (string, error) {
	if len(audio) == 0 {
		return "", lang.Errorf("녹음된 음성이 비어 있습니다")
	}
	if len(audio) > MaxAudioBytes {
		return "", lang.Errorf("음성 데이터가 너무 큽니다 (최대 25 MiB)")
	}
	endpoint, err := Endpoint(cfg.URL)
	if err != nil {
		return "", err
	}
	body, header, err := buildForm(cfg, fallbackLang, filename, contentType, audio, vocabulary)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return "", lang.Errorf("음성 인식 요청을 만들지 못했습니다: %w", err)
	}
	req.Header.Set("Content-Type", header)
	httpClient := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if client != nil {
		httpClient.Transport = client.Transport
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", lang.Errorf("로컬 음성 서버에 연결할 수 없습니다: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", lang.Errorf("음성 서버 응답을 읽지 못했습니다: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", statusError(resp.StatusCode, data)
	}
	return parseTranscript(resp.Header.Get("Content-Type"), data)
}

func buildForm(cfg config.VoiceSettings, fallbackLang lang.Language, filename, contentType string, audio []byte, vocabulary bool) (*bytes.Buffer, string, error) {
	if strings.TrimSpace(filename) == "" {
		filename = "voice.webm"
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+sanitizeFilename(filename)+`"`)
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(audio); err != nil {
		return nil, "", err
	}
	if err := writeFormFields(w, cfg, fallbackLang, vocabulary); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

func writeFormFields(w *multipart.Writer, cfg config.VoiceSettings, fallbackLang lang.Language, vocabulary bool) error {
	if err := w.WriteField("response_format", "json"); err != nil {
		return err
	}
	if model := strings.TrimSpace(cfg.Model); model != "" {
		if err := w.WriteField("model", model); err != nil {
			return err
		}
	}
	if code := languageHint(cfg.Language, fallbackLang); code != "" {
		if err := w.WriteField("language", code); err != nil {
			return err
		}
	}
	if vocabulary {
		prompt := strings.TrimSpace(cfg.WakeWord)
		if prompt == "" {
			prompt = "Theora"
			code := strings.ToLower(strings.ReplaceAll(languageHint(cfg.Language, fallbackLang), "_", "-"))
			base, _, _ := strings.Cut(code, "-")
			// The hint follows the spoken language, which can differ from the screen language.
			if base == "ko" || base == "ja" {
				prompt = lang.Language(base).Say("테오라") + ", Theora"
			}
		}
		return w.WriteField("prompt", prompt)
	}
	return nil
}

func sanitizeFilename(name string) string {
	clean := strings.NewReplacer(`"`, "", `\`, "", "/", "", "\r", "", "\n", "").Replace(strings.TrimSpace(name))
	if clean == "" {
		return "voice.webm"
	}
	return clean
}

func languageHint(configured string, fallback lang.Language) string {
	if code := strings.TrimSpace(configured); code != "" {
		return code
	}
	switch fallback {
	case lang.Korean, "":
		return "ko"
	default:
		code, _, _ := strings.Cut(string(fallback), "-")
		return code
	}
}

func statusError(status int, body []byte) error {
	var apiErr struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &apiErr) == nil {
		msg := strings.TrimSpace(apiErr.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(apiErr.Message)
		}
		if msg != "" {
			return lang.Errorf("음성 서버 오류 (HTTP %d): %s", status, msg)
		}
	}
	return lang.Errorf("음성 서버 오류 (HTTP %d)", status)
}

func parseTranscript(contentType string, data []byte) (string, error) {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "text/plain") {
		return strings.TrimSpace(string(data)), nil
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", lang.Errorf("음성 서버 응답 형식을 읽지 못했습니다: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}

// Test verifies the local speech server by sending a short silent WAV clip in memory.
func Test(ctx context.Context, client *http.Client, cfg config.VoiceSettings, fallbackLang lang.Language) error {
	_, err := transcribe(ctx, client, cfg, fallbackLang, "test.wav", "audio/wav", silentWAV(), false)
	return err
}

// Probe checks whether a loopback speech server port accepts connections without sending external traffic.
func Probe(ctx context.Context, rawURL string) error {
	base, err := config.ValidateVoiceURL(rawURL)
	if err != nil {
		return err
	}
	if base == "" {
		return lang.Errorf("로컬 음성 서버 주소가 설정되지 않았습니다")
	}
	u, err := url.Parse(base)
	if err != nil {
		return lang.Errorf("음성 서버 주소 형식이 올바르지 않습니다")
	}
	addr := u.Host
	if u.Port() == "" {
		port := "80"
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		}
		addr = net.JoinHostPort(u.Hostname(), port)
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return lang.Errorf("연결할 수 없음")
	}
	_ = conn.Close()
	return nil
}

// silentWAV generates 0.5 seconds of 16 kHz mono 16-bit silent PCM WAV bytes in memory.
func silentWAV() []byte {
	const (
		sampleRate = 16000
		channels   = 1
		bits       = 16
		samples    = sampleRate / 2
		dataSize   = samples * channels * (bits / 8)
	)
	var buf bytes.Buffer
	buf.Grow(44 + dataSize)
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*channels*(bits/8)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(channels*(bits/8)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(bits))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}
