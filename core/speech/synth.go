package speech

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

// How the voices read: as fast as the person chose them, in as many steps as the makers of the model advise.
const (
	speakerSpeed = 1.2
	speakerSteps = 8
	speakerPause = .2
)

// The structures of the library's C header, sherpa-onnx/c-api/c-api.h of speakerVersion. They change with it.
type (
	vitsConfig struct {
		model, lexicon, tokens, data *byte
		noise, noiseW, length        float32
		dict                         *byte
	}
	matchaConfig struct {
		acoustic, vocoder, lexicon, tokens, data *byte
		noise, length                            float32
		dict                                     *byte
	}
	kokoroConfig struct {
		model, voices, tokens, data *byte
		length                      float32
		dict, lexicon, language     *byte
	}
	kittenConfig struct {
		model, voices, tokens, data *byte
		length                      float32
		lexicon                     *byte
	}
	zipvoiceConfig struct {
		tokens, encoder, decoder, vocoder, data, lexicon *byte
		scale, shift, rms, guidance                      float32
	}
	pocketConfig struct {
		flow, main, encoder, decoder, conditioner, vocabulary, scores *byte
		cache                                                         int32
	}
	supertonicConfig struct {
		duration, text, vector, vocoder, settings, indexer, voices *byte
	}
	modelConfig struct {
		vits           vitsConfig
		threads, debug int32
		provider       *byte
		matcha         matchaConfig
		kokoro         kokoroConfig
		kitten         kittenConfig
		zipvoice       zipvoiceConfig
		pocket         pocketConfig
		supertonic     supertonicConfig
	}
	synthConfig struct {
		model     modelConfig
		rules     *byte
		sentences int32
		archives  *byte
		pause     float32
	}
	sentenceConfig struct {
		pause, speed              float32
		voice                     int32
		reference                 *float32
		referenceSize, sampleRate int32
		referenceText             *byte
		steps                     int32
		extra                     *byte
		phonemes, phonemeSizes    *int32
		phonemeSentences          int32
		tokens                    **byte
		tokenSizes                *int32
		tokenSentences            int32
	}
	generated struct {
		samples     *float32
		count, rate int32
	}
)

// synth is the speech model in the memory of this process.
type synth struct {
	model    uintptr
	generate func(model uintptr, text *byte, config *sentenceConfig, progress, argument uintptr) *generated
	free     func(*generated)
}

func cString(s string) *byte { return &append([]byte(s), 0)[0] }

func loadSynth(root string) (*synth, error) {
	library, err := openLibrary(filepath.Join(root, "bin", speakerLibrary()))
	if err != nil {
		return nil, err
	}
	s := &synth{}
	var create func(*synthConfig) uintptr
	purego.RegisterLibFunc(&create, library, "SherpaOnnxCreateOfflineTts")
	purego.RegisterLibFunc(&s.generate, library, "SherpaOnnxOfflineTtsGenerateWithConfig")
	purego.RegisterLibFunc(&s.free, library, "SherpaOnnxDestroyOfflineTtsGeneratedAudio")
	file := func(i int) *byte { return cString(filepath.Join(root, "models", speakerFiles[i].name)) }
	s.model = create(&synthConfig{sentences: 1, pause: speakerPause, model: modelConfig{
		threads: int32(min(4, max(1, runtime.NumCPU()/2))), provider: cString("cpu"),
		supertonic: supertonicConfig{file(0), file(1), file(2), file(3), file(4), file(5), file(6)},
	}})
	if s.model == 0 {
		return nil, errors.New("the speech model could not be read")
	}
	return s, nil
}

func (s *synth) sound(q sentence) ([]byte, error) {
	language, err := json.Marshal(map[string]string{"lang": q.Language})
	if err != nil {
		return nil, err
	}
	g := s.generate(s.model, cString(q.Text), &sentenceConfig{pause: speakerPause, speed: speakerSpeed, voice: int32(q.Voice), steps: speakerSteps, extra: cString(string(language))}, 0, 0)
	if g == nil {
		return nil, fmt.Errorf("the speech model made no sound of %q", q.Text)
	}
	defer s.free(g)
	rate := int(g.rate)
	samples := trimmed(unsafe.Slice(g.samples, g.count), rate)
	if q.Half {
		samples, rate = halved(samples), rate/2
	}
	return wavFile(samples, rate), nil
}

// RunSpeaker is the process that holds the model under root. It ends with its input.
func RunSpeaker(root string, in io.Reader, out io.Writer) error {
	reply := func(sound []byte, err error) error {
		a := answer{Bytes: len(sound)}
		if err != nil {
			a.Error = err.Error()
		}
		if err := json.NewEncoder(out).Encode(a); err != nil {
			return err
		}
		_, err = out.Write(sound)
		return err
	}
	s, err := loadSynth(root)
	if err := errors.Join(reply(nil, err), err); err != nil {
		return err
	}
	for sentences := json.NewDecoder(in); ; {
		var q sentence
		if err := sentences.Decode(&q); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if err := reply(s.sound(q)); err != nil {
			return err
		}
	}
}
