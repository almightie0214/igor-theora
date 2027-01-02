package speech

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// The library and the model belong together: the files of the model are in the form this version of the library reads.
const speakerVersion = "v2.0.4"
const speakerModel = "supertonic-3-int8-2026-05-11"
const speakerModelURL = "https://huggingface.co/csukuangfj2/sherpa-onnx-supertonic-3-tts-int8-2026-05-11/resolve/cca5a0e6c96e1d2c720986bf7e75fcc81dee3ae4/"

type speakerFile struct {
	name string
	size int64
}

var speakerFiles = []speakerFile{{"duration_predictor.int8.onnx", 3700147}, {"text_encoder.int8.onnx", 36416150}, {"vector_estimator.int8.onnx", 78400833}, {"vocoder.int8.onnx", 25991073}, {"tts.json", 8253}, {"unicode_indexer.bin", 262144}, {"voice.bin", 517168}}

// speakerArchive is what holds the library for this computer. The ones for Windows need no runtime of Visual C++.
func speakerArchive() (speakerFile, bool) {
	archive, ok := map[string]speakerFile{
		"windows/amd64": {"win-x64-shared-MT-Release-lib", 8720908},
		"windows/arm64": {"win-arm64-shared-MT-Release-lib", 8283983},
		"linux/amd64":   {"linux-x64-shared-lib", 10803890},
		"linux/arm64":   {"linux-aarch64-shared-cpu-lib", 13572156},
	}[runtime.GOOS+"/"+runtime.GOARCH]
	return archive, ok
}

func speakerLibrary() string {
	if runtime.GOOS == "windows" {
		return "sherpa-onnx-c-api.dll"
	}
	return "libsherpa-onnx-c-api.so"
}

type speakerInstallation struct {
	Version     string    `json:"version"`
	Model       string    `json:"model"`
	InstalledAt time.Time `json:"installed_at"`
}

// SpeakerStatus tells what reads answers aloud on this PC and how far its download is.
type SpeakerStatus struct {
	Progress
	Supported bool     `json:"supported"`
	Installed bool     `json:"installed"`
	Voice     string   `json:"voice"` // the chosen one of the voices, or config.DeviceVoice
	Voices    []string `json:"voices"`
	SizeBytes int64    `json:"size_bytes"` // what there is to download
	DiskBytes int64    `json:"disk_bytes"`
	LastError string   `json:"last_error"`
}

// Speaker reads text aloud: it keeps the files of the speech model and the process that holds it in memory.
type Speaker struct {
	installer
	program   string // this executable, which is that process as well
	installed speakerInstallation
	process   *speakerProcess
	idle      *time.Timer
	lastError string
}

// NewSpeaker reads what is installed and starts nothing.
func NewSpeaker(ctx context.Context, home, program string, transport http.RoundTripper, changed func()) *Speaker {
	s := &Speaker{program: program}
	s.open(ctx, filepath.Join(home, "speaker"), transport, changed, &s.installed)
	// A failure to end the process shows when the next one starts or the files go.
	s.idle = time.AfterFunc(speakerRest, func() { _ = s.Stop() })
	return s
}

func (s *Speaker) installedLocked() bool {
	if s.installed.Version != speakerVersion || s.installed.Model != speakerModel || !regularFile(filepath.Join(s.root, "bin", speakerLibrary())) {
		return false
	}
	return !slices.ContainsFunc(speakerFiles, func(f speakerFile) bool { return !regularFile(filepath.Join(s.root, "models", f.name)) })
}

// Status starts and downloads nothing.
func (s *Speaker) Status(cfg config.VoiceSettings) SpeakerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	archive, supported := speakerArchive()
	status := SpeakerStatus{Progress: s.progress, Supported: supported, Installed: s.installedLocked(), Voice: cmp.Or(cfg.Speaker, config.SpeakerVoices[0]), Voices: config.SpeakerVoices, SizeBytes: archive.size, DiskBytes: s.diskBytes(), LastError: s.lastError}
	for _, f := range speakerFiles {
		status.SizeBytes += f.size
	}
	return status
}

// Install starts one cancellable download of what is missing.
func (s *Speaker) Install() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	archive, ok := speakerArchive()
	if !ok {
		return lang.Errorf("이 운영체제에서는 기기 음성으로 읽습니다")
	}
	if err := s.startable(); err != nil {
		return err
	}
	replace := s.installed.Version != speakerVersion || !regularFile(filepath.Join(s.root, "bin", speakerLibrary()))
	total := int64(0)
	if replace {
		total = archive.size
	}
	for _, f := range speakerFiles {
		if !regularFile(filepath.Join(s.root, "models", f.name)) {
			total += f.size
		}
	}
	s.start(max(total, 1), func(ctx context.Context) error { return s.installFiles(ctx, archive.name, replace) })
	return nil
}

func (s *Speaker) installFiles(ctx context.Context, archive string, replace bool) error {
	if err := os.MkdirAll(filepath.Join(s.root, "models"), 0700); err != nil {
		return err
	}
	if replace {
		url := "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + speakerVersion + "/sherpa-onnx-" + speakerVersion + "-" + archive + ".tar.bz2"
		if err := s.unpack(ctx, url, speakerLibrary()); err != nil {
			return err
		}
	}
	for _, f := range speakerFiles {
		if err := s.downloadModel(ctx, f.name, speakerModelURL+f.name, "model"); err != nil {
			return err
		}
	}
	s.op.Lock()
	defer s.op.Unlock()
	if err := errors.Join(ctx.Err(), s.stopLocked()); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	installed := speakerInstallation{speakerVersion, speakerModel, time.Now().UTC()}
	var err error
	if replace {
		err = s.replace(filepath.Join(s.root, "tmp", "bin"), "bin", installed)
	} else {
		err = s.record(installed)
	}
	if err != nil {
		return err
	}
	s.installed, s.lastError = installed, ""
	return nil
}

// Uninstall removes the files after ending their download and the process that has them open.
func (s *Speaker) Uninstall() error {
	if err := s.remove(s.stopLocked); err != nil {
		return err
	}
	s.mu.Lock()
	s.installed, s.lastError = speakerInstallation{}, ""
	s.mu.Unlock()
	s.notify()
	return nil
}

func (s *Speaker) usable() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.installedLocked() {
		return lang.Errorf("먼저 읽는 목소리를 내려받으세요")
	}
	return s.ctx.Err()
}

// Ready takes the model into memory before there is a sentence to read.
func (s *Speaker) Ready() error {
	s.op.Lock()
	defer s.op.Unlock()
	if err := s.usable(); err != nil {
		return err
	}
	return s.failed(s.runningLocked())
}

// Speak makes the sound of a sentence as a WAV file, with half as many samples where half is enough. Neither a sound
// nor an error comes back where there is nothing the model can read: no words, or those of a language it does not know.
func (s *Speaker) Speak(ctx context.Context, text, voice string, half bool, screen lang.Language) ([]byte, error) {
	code, words := reading(text, screen)
	s.op.Lock()
	defer s.op.Unlock()
	// Whoever stopped listening while another sentence was made needs this one no more.
	if err := errors.Join(ctx.Err(), s.usable()); err != nil || words == "" {
		return nil, err
	}
	if err := s.runningLocked(); err != nil {
		return nil, s.failed(err)
	}
	sound, err := s.process.ask(sentence{Text: words, Language: code, Voice: slices.Index(config.SpeakerVoices, voice), Half: half})
	if err != nil {
		err = errors.Join(err, s.stopLocked())
	}
	return sound, s.failed(err)
}

// failed keeps why the last sentence was not read for the settings, or that it was.
func (s *Speaker) failed(err error) error {
	if err != nil {
		err = lang.Errorf("소리를 만들지 못했습니다: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastError = ""
	if err != nil {
		s.lastError = err.Error()
	}
	return err
}

// Close cancels a download and ends the process.
func (s *Speaker) Close() error {
	s.cancel()
	s.idle.Stop()
	return errors.Join(s.Cancel(), s.Stop())
}
