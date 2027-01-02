package speech

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Pin the complete model set to the reader shipped with the console.
const engineVersion = "688bb321efd4609a4ff1378647faba0a6ce4e48e"
const modelURL = "https://huggingface.co/TelegramMessenger/TinyASR/resolve/" + engineVersion + "/models/"

var models = []struct {
	name             string
	compressed, size int64
}{
	{"silero_vad.onnx", 1936861, 2204103},
	{"tinylid.bin", 3877996, 4443098},
	{"ko.tzf", 37771646, 42241406},
	{"zh.tzf", 37248428, 49852403},
	{"ja.tzf", 38764152, 43302166},
	{"en-ru-uk.tzf", 33400935, 38257705},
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

// The script is a choice of spelling, not something a language detector can hear.
func localCode(code string) string {
	code = strings.ToLower(strings.ReplaceAll(code, "_", "-"))
	base, rest, _ := strings.Cut(code, "-")
	switch base {
	case "ko", "ja", "en", "auto":
		return base
	case "zh":
		script, _, _ := strings.Cut(rest, "-")
		switch script {
		case "tw", "hk", "mo", "hant":
			return "zh-Hant"
		}
		return "zh"
	}
	return ""
}
