package main_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestVoiceSpeechAndLocalSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	prompts := make(chan string, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect/v1/audio/transcriptions" {
			http.Redirect(w, r, "/v1/audio/transcriptions", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("speech path: %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		if !slices.Contains([]string{"ko", "en", "ja"}, r.FormValue("language")) || r.FormValue("model") != "local-whisper" {
			t.Error("speech model/language missing")
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		prompts <- r.FormValue("prompt")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"text":"현재 상태를 알려 줘"}`)
	}))
	defer server.Close()
	c := startConsole(t, home, profile, server.URL)
	settings := map[string]any{"url": server.URL, "model": "local-whisper", "language": "ko", "silence_ms": 1400, "announce_alert": true}
	c.call("PUT", "/api/settings/console", map[string]any{"voice": settings}, 200)
	c.call("POST", "/api/voice/ready", nil, 200)
	var engine struct{ Mode string }
	c.get("/api/voice/engine", &engine)
	if engine.Mode != "custom" {
		t.Fatalf("legacy URL did not select custom speech: %+v", engine)
	}
	if text := string(c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)); !strings.Contains(text, "현재 상태") {
		t.Fatal(text)
	}
	voicePromptForms(t, c, prompts)
	voiceMultipart(t, c)
	c.call("POST", "/api/voice/test", map[string]string{"url": server.URL + "/redirect"}, 502)
	c.call("POST", "/api/voice/transcribe", []byte{}, 400)
	c.call("POST", "/api/voice/transcribe", make([]byte, (25<<20)+1), 413)
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"url": "http://192.0.2.1:8080"}}, 400)
	c.call("POST", "/api/voice/test", map[string]string{"url": "http://192.0.2.1:8080"}, 400)
	voiceMovedSettings(t, c, server.URL)
	var checks []struct{ Name, Value, Problem string }
	c.get("/api/checks", &checks)
	found := false
	for _, check := range checks {
		if check.Name == "voice" {
			found = check.Problem == "" && check.Value == "연결됨"
		}
	}
	if !found {
		t.Fatalf("voice check: %+v", checks)
	}
	voiceNoAudioFiles(t, home, profile)
	server.Close()
	c.call("POST", "/api/voice/ready", nil, 409)
	c.call("POST", "/api/voice/transcribe", []byte("audio"), 502)
	c.call("POST", "/api/voice/test", nil, 502)
}

func voiceMultipart(t *testing.T, c *testConsole) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("audio", "voice.mp4")
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte("audio"))
	form.Close()
	r, _ := http.NewRequestWithContext(t.Context(), "POST", c.base+"/api/voice/transcribe", &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("Origin", c.base)
	resp, err := c.client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(responseDetail(resp))
	}
}

func voiceMovedSettings(t *testing.T, c *testConsole, address string) {
	t.Helper()
	c.waitCleanup()
	exported := c.call("GET", "/api/settings/moved", nil, 200)
	var file struct{ Console map[string]any }
	if err := json.Unmarshal(exported, &file); err != nil {
		t.Fatal(err)
	}
	if _, exists := file.Console["voice"]; exists {
		t.Fatal("PC-local voice settings exported")
	}
	c.call("POST", "/api/settings/moved", map[string]any{"text": `{"theora_settings":1,"console":{"theme":"dark"}}`, "take": []string{"console"}}, 200)
	var settings struct {
		Voice config.VoiceSettings
		Theme string
	}
	c.get("/api/settings/console", &settings)
	if settings.Voice.URL != address || settings.Theme != "dark" {
		t.Fatalf("import overwrote local settings: %+v", settings)
	}
}

func voicePromptForms(t *testing.T, c *testConsole, prompts <-chan string) {
	t.Helper()
	check := func(want string) {
		t.Helper()
		if got := <-prompts; got != want {
			t.Fatalf("speech prompt %q, want %q", got, want)
		}
	}
	check("테오라, Theora")
	c.call("POST", "/api/voice/test", nil, 200)
	check("")
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"wake_word": " 자비스, 로라 "}}, 200)
	c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)
	check("자비스, 로라")
	c.call("POST", "/api/voice/test", nil, 200)
	check("")
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"wake_word": "", "language": "en"}}, 200)
	c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)
	check("Theora")
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"language": "ja"}}, 200)
	c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)
	check("テオラ, Theora")
	// The hint keeps the spoken language's name on a screen in another language.
	c.call("PUT", "/api/settings/console", map[string]any{"language": "en", "voice": map[string]string{"language": "ko"}}, 200)
	c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)
	check("테오라, Theora")
	c.call("PUT", "/api/settings/console", map[string]any{"language": "ko"}, 200)
}

// Audio belongs only to the request, not the home, profile, or a separate voice history.
func voiceNoAudioFiles(t *testing.T, roots ...string) {
	t.Helper()
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".wav", ".webm", ".mp4", ".ogg":
				t.Errorf("audio persisted: %s", path)
			}
			if entry.Name() == "voice-session.jsonl" || entry.IsDir() && entry.Name() == "voice" {
				t.Errorf("separate voice storage created: %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestVoiceSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	var settings struct{ Voice config.VoiceSettings }
	c.get("/api/settings/console", &settings)
	if settings.Voice.WakeWord != "" || settings.Voice.SpeakReply != nil {
		t.Fatalf("unexpected configured defaults: %+v", settings.Voice)
	}
	for _, word := range []string{strings.Repeat("가", 81), "wake\nword", "wake\tword", "wake\x00word"} {
		c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"wake_word": word}}, 400)
	}
	word := "안녕 테오라, hello theora"
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]any{"wake_word": word, "speak_reply": false}}, 200)
	c.get("/api/settings/console", &settings)
	saved, err := config.ReadConsole(home)
	if err != nil || settings.Voice.WakeWord != word || saved.Voice.WakeWord != word || settings.Voice.SpeakReply == nil || *settings.Voice.SpeakReply {
		t.Fatalf("voice settings: %+v %v", settings.Voice, err)
	}
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]bool{"speak_reply": true}}, 200)
	c.get("/api/settings/console", &settings)
	if settings.Voice.SpeakReply == nil || !*settings.Voice.SpeakReply {
		t.Fatal("speech setting not saved")
	}
	c.call("GET", "/api/voice/session", nil, 404)
	var roles struct{ Roles map[string]any }
	c.get("/api/settings/roles", &roles)
	if _, exists := roles.Roles["voice"]; exists {
		t.Fatal("obsolete voice role exposed")
	}
	voiceNoAudioFiles(t, home, profile)
}
