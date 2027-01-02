package main_test

import (
	"encoding/binary"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// speechLibrary stands in for the library that runs the speech model, with the structures of its header. What it is
// asked to say comes back as the sound: every letter is a sample between a quarter and three quarters.
const speechLibrary = `
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
typedef struct { const char *model, *lexicon, *tokens, *data; float noise, noise_w, length; const char *dict; } Vits;
typedef struct { const char *acoustic, *vocoder, *lexicon, *tokens, *data; float noise, length; const char *dict; } Matcha;
typedef struct { const char *model, *voices, *tokens, *data; float length; const char *dict, *lexicon, *lang; } Kokoro;
typedef struct { const char *model, *voices, *tokens, *data; float length; const char *lexicon; } Kitten;
typedef struct { const char *tokens, *encoder, *decoder, *vocoder, *data, *lexicon; float scale, shift, rms, guidance; } Zipvoice;
typedef struct { const char *flow, *main, *encoder, *decoder, *conditioner, *vocabulary, *scores; int32_t cache; } Pocket;
typedef struct { const char *file[7]; } Supertonic;
typedef struct { Vits vits; int32_t threads, debug; const char *provider; Matcha matcha; Kokoro kokoro; Kitten kitten; Zipvoice zipvoice; Pocket pocket; Supertonic supertonic; } Model;
typedef struct { Model model; const char *rules; int32_t sentences; const char *archives; float pause; } Config;
typedef struct { float pause, speed; int32_t voice; const float *reference; int32_t reference_size, sample_rate; const char *reference_text; int32_t steps; const char *extra; const int32_t *phonemes, *phoneme_sizes; int32_t phoneme_sentences; const char *const *tokens; const int32_t *token_sizes; int32_t token_sentences; } Sentence;
typedef struct { float *samples; int32_t n, rate; } Audio;
const void *SherpaOnnxCreateOfflineTts(const Config *c) {
  if (strcmp(c->model.provider, "cpu") || c->model.threads < 1 || c->pause <= 0) return NULL;
  for (int i = 0; i < 7; i++) {
    FILE *f = fopen(c->model.supertonic.file[i], "rb");
    if (!f) return NULL;
    fclose(f);
  }
  return c->model.provider;
}
const Audio *SherpaOnnxOfflineTtsGenerateWithConfig(const void *tts, const char *text, const Sentence *s, void *callback, void *arg) {
  if (strstr(text, "crash")) { fprintf(stderr, "the library broke\n"); exit(3); }
  Audio *a = malloc(sizeof *a);
  char *all = malloc(strlen(text) + 200);
  a->n = sprintf(all, "%d %.1f %d %s %s", s->voice, s->speed, s->steps, s->extra, text);
  a->rate = 44100;
  a->samples = malloc(a->n * sizeof(float));
  for (int i = 0; i < a->n; i++) a->samples[i] = 0.25f + (unsigned char)all[i] / 512.0f;
  free(all);
  return a;
}
void SherpaOnnxDestroyOfflineTtsGeneratedAudio(const Audio *a) { free(a->samples); free((void *)a); }
`

// speechLibraryArchive is the download that holds the library.
func speechLibraryArchive(t *testing.T, dir string) []byte {
	t.Helper()
	source, name, tar := filepath.Join(dir, "speech.c"), "libsherpa-onnx-c-api.so", "tar"
	if runtime.GOOS == "windows" {
		name, tar = "sherpa-onnx-c-api.dll", filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
	}
	testdir.Write(t, source, speechLibrary)
	if err := os.MkdirAll(filepath.Join(dir, "release", "lib"), 0700); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "library.tar.bz2")
	for _, args := range [][]string{{"gcc", "-shared", "-fPIC", "-o", filepath.Join(dir, "release", "lib", name), source}, {tar, "-cjf", archive, "-C", dir, "release"}} {
		if out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type speakerStatus struct {
	Supported, Installed, Installing bool
	Voice, Error                     string
	LastError                        string `json:"last_error"`
}

func (c *testConsole) speaker() (s speakerStatus) {
	c.t.Helper()
	c.get("/api/voice/speaker", &s)
	return s
}

func (c *testConsole) installSpeaker() {
	c.t.Helper()
	c.call("POST", "/api/voice/speaker/install", nil, 200)
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if s := c.speaker(); !s.Installing {
			if !s.Installed || s.Error != "" {
				c.t.Fatalf("install: %+v", s)
			}
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatal("the voice did not come")
		}
	}
}

// speak tells what the model was asked for and the sample rate of the sound that came back.
func (c *testConsole) speak(body map[string]any) (string, int) {
	c.t.Helper()
	wav := c.call("POST", "/api/voice/speak", body, 200)
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || int(binary.LittleEndian.Uint32(wav[40:])) != len(wav)-44 {
		c.t.Fatalf("no WAV file: %d bytes", len(wav))
	}
	var words []byte
	for i := 44; i < len(wav); i += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(wav[i:]))) / 32767
		if sample < .2 {
			break
		}
		words = append(words, byte((sample-.25)*512+.5))
	}
	return string(words), int(binary.LittleEndian.Uint32(wav[24:]))
}

func TestVoiceSpeaker(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	archive := speechLibraryArchive(t, profile)
	var mu sync.Mutex
	downloads := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		downloads[filepath.Base(r.URL.Path)]++
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, ".tar.bz2") {
			w.Write(archive)
			return
		}
		w.Write([]byte("model fixture"))
	}))
	defer server.Close()
	c := startConsole(t, home, profile, server.URL)
	if s := c.speaker(); !s.Supported || s.Installed || s.Voice != "F1" {
		t.Fatalf("before: %+v", s)
	}
	c.call("POST", "/api/voice/speak", map[string]any{"text": "안녕하세요."}, 502)
	if s := c.speaker(); s.LastError != "" {
		t.Fatalf("a voice that is not there yet is no failure: %+v", s)
	}
	c.installSpeaker()
	c.call("POST", "/api/voice/speaker/start", nil, 200)
	checkReading(t, c)
	checkChoice(t, c)
	checkBrokenLibrary(t, c)
	c.quit() // it waits for every process the console started
	// What another program holds of a broken download keeps neither the console nor the voice from starting.
	left := filepath.Join(home, "speaker", "tmp", "left.part")
	testdir.Write(t, left, "half a file")
	held, err := os.Open(left)
	if err != nil {
		t.Fatal(err)
	}
	c = startConsole(t, home, profile, server.URL)
	if s := c.speaker(); !s.Installed || s.Voice != "M2" || runtime.GOOS == "windows" && !strings.Contains(s.Error, left) {
		t.Errorf("after a restart: %+v", s)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	c.speak(map[string]any{"text": "네."})
	c.call("DELETE", "/api/voice/speaker", nil, 200)
	if _, err := os.Stat(filepath.Join(home, "speaker")); !os.IsNotExist(err) {
		t.Fatalf("files remain: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(downloads) != 8 || slices.Max(slices.Collect(maps.Values(downloads))) != 1 {
		t.Errorf("each file is downloaded once: %v", downloads)
	}
}

// checkReading looks at the words the model gets for what stands in an answer.
func checkReading(t *testing.T, c *testConsole) {
	t.Helper()
	for _, line := range []struct{ text, want string }{
		{"웹 시험 132개와 v0.6.5, 오후 3시 25분.", `0 1.2 8 {"lang":"ko"} 웹 시험 백삼십이 개와 버전 영 점 육 점 오, 오후 세 시 이십오 분.`},
		{"PR #140은 3~5개월, 전체 1,024개의 37.5%.", `0 1.2 8 {"lang":"ko"} 피알 백사십 번은 삼 개월에서 오 개월, 전체 천이십사 개의 삼십칠 점 오 퍼센트.`},
		{"OpenAI와 HTTP → 2027-01-02, 15:30에 20명, 3번 방법을 3번.", `0 1.2 8 {"lang":"ko"} 오픈에이아이와 에이치티티피 , 이천이십칠 년 일월 이 일, 십오 시 삼십 분에 스무 명, 삼 번 방법을 세 번.`},
		{"AGENTS.md와 voice.test.ts, THEORA_HOME을 고쳤습니다.", `0 1.2 8 {"lang":"ko"} Agents 점 엠디와 voice 점 test 점 티에스, Theora Home을 고쳤습니다.`},
		{"132件を15:30に公開。", `0 1.2 8 {"lang":"ja"} 百三十二件を十五時三十分に公開。`},
		{"PR #140 is in v0.6.5.", `0 1.2 8 {"lang":"en"} PR number 140 is in version 0.6.5.`},
	} {
		if got, rate := c.speak(map[string]any{"text": line.text}); got != line.want || rate != 44100 {
			t.Errorf("%s\n got %s (%d Hz)\nwant %s", line.text, got, rate, line.want)
		}
	}
	// The device reads what the model cannot.
	for _, text := range []string{"测试通过。", "→ ✅"} {
		c.call("POST", "/api/voice/speak", map[string]any{"text": text}, 204)
	}
	if _, rate := c.speak(map[string]any{"text": "폰에서 듣습니다.", "half": true}); rate != 22050 {
		t.Errorf("half the sound: %d Hz", rate)
	}
}

// checkChoice leaves M2 as the voice that reads.
func checkChoice(t *testing.T, c *testConsole) {
	t.Helper()
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"speaker": "nobody"}}, 400)
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"speaker": "M2"}}, 200)
	if got, _ := c.speak(map[string]any{"text": "네."}); !strings.HasPrefix(got, "6 ") {
		t.Errorf("the chosen voice does not read: %s", got)
	}
	if got, _ := c.speak(map[string]any{"text": "네.", "voice": "F3"}); !strings.HasPrefix(got, "2 ") {
		t.Errorf("the tried voice does not read: %s", got)
	}
}

// checkBrokenLibrary sees a library that breaks take only its own process along.
func checkBrokenLibrary(t *testing.T, c *testConsole) {
	t.Helper()
	var failure struct{ Error string }
	if err := json.Unmarshal(c.call("POST", "/api/voice/speak", map[string]any{"text": "crash"}, 502), &failure); err != nil || !strings.Contains(failure.Error, "the library broke") {
		t.Errorf("the reason is missing: %+v %v", failure, err)
	}
	if s := c.speaker(); !strings.Contains(s.LastError, "the library broke") {
		t.Errorf("the settings do not tell the reason: %+v", s)
	}
	if got, _ := c.speak(map[string]any{"text": "다시."}); !strings.HasSuffix(got, " 다시.") {
		t.Errorf("after the failure: %s", got)
	}
	if s := c.speaker(); s.LastError != "" {
		t.Errorf("the failure stays: %+v", s)
	}
}
