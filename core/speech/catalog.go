package speech

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

const engineVersion = "b5907"
const vadName = "ggml-silero-v5.1.2.bin"
const vadURL = "https://huggingface.co/ggml-org/whisper-vad/resolve/main/" + vadName

// Model describes a downloadable speech recognition model.
type Model struct {
	ID          string `json:"id"`
	SizeMB      int    `json:"size_mb"`
	EnglishOnly bool   `json:"english_only"`
	Downloaded  bool   `json:"downloaded"`
}

var models = []Model{{ID: "base.en", SizeMB: 148, EnglishOnly: true}, {ID: "small.en", SizeMB: 488, EnglishOnly: true}, {ID: "large-v3-turbo-q5_0", SizeMB: 574}, {ID: "large-v3-turbo", SizeMB: 1620}}

func modelByID(id string) (Model, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

func modelFile(id string) string { return "ggml-" + id + ".bin" }
func modelURL(id string) string {
	return "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + modelFile(id)
}
func effectiveLanguage(cfg config.VoiceSettings, fallback lang.Language) string {
	if s := strings.TrimSpace(cfg.Language); s != "" {
		return s
	}
	if fallback == "" {
		return "ko"
	}
	return string(fallback)
}
func english(code string) bool {
	code = strings.ToLower(strings.ReplaceAll(code, "_", "-"))
	return code == "en" || strings.HasPrefix(code, "en-")
}
func recommended(h hardware, code string) string {
	if h.HasCUDA && h.VRAMMB >= 6*1024 {
		return "large-v3-turbo"
	}
	if english(code) {
		return "small.en"
	}
	return "large-v3-turbo-q5_0"
}
func archiveURL(accelerator string) (string, error) {
	name := ""
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		name = "whisper-bin-x64.zip"
		if accelerator == "cuda" {
			name = "whisper-bin-win-cuda-12.4.0-x64.zip"
		}
	case "windows/arm64":
		name = "whisper-bin-win-cpu-arm64.zip"
	case "linux/amd64":
		name = "whisper-bin-ubuntu-x64.tar.gz"
	case "linux/arm64":
		name = "whisper-bin-ubuntu-arm64.tar.gz"
	default:
		return "", lang.Errorf("이 운영체제에서는 자동 음성 설치를 지원하지 않습니다")
	}
	return "https://github.com/ggml-org/whisper.cpp/releases/download/" + engineVersion + "/" + name, nil
}
func serverName() string {
	if runtime.GOOS == "windows" {
		return "whisper-server.exe"
	}
	return "whisper-server"
}
func (e *Engine) modelPath(id string) string { return filepath.Join(e.root, "models", modelFile(id)) }
