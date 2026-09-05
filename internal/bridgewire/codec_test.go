package bridgewire

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

const codecTestSpawnID = "0123456789abcdef0123456789abcdef"

func TestEventCodecWritesNewlineDelimitedProtocolFrame(t *testing.T) {
	var output bytes.Buffer
	event := Event{Version: Version, Type: EventReady, SpawnID: codecTestSpawnID, Seq: 0}
	if err := EncodeEvent(&output, event); err != nil {
		t.Fatalf("EncodeEvent() error = %v", err)
	}
	if !bytes.HasSuffix(output.Bytes(), []byte("\n")) {
		t.Fatalf("encoded event is not newline terminated: %q", output.Bytes())
	}
	decoded, err := NewEventDecoder(&output).Decode()
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if decoded != event {
		t.Fatalf("decoded event = %#v, want %#v", decoded, event)
	}
}

func TestCommandCodecIgnoresUnknownOptionalFields(t *testing.T) {
	input := strings.NewReader(`{"v":1,"type":"shutdown","spawn_id":"` + codecTestSpawnID + `","reason":"maestro_stop","future":true}` + "\n")
	command, err := NewCommandDecoder(input).Decode()
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	want := Command{Version: Version, Type: CommandShutdown, SpawnID: codecTestSpawnID, Reason: ReasonMaestroStop}
	if command != want {
		t.Fatalf("command = %#v, want %#v", command, want)
	}
}

func TestCodecRejectsInvalidAndOversizedFrames(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  error
	}{
		{name: "malformed JSON", input: "{\n", want: ErrInvalidFrame},
		{name: "unknown version", input: `{"v":2,"type":"shutdown","spawn_id":"` + codecTestSpawnID + `","reason":"maestro_stop"}` + "\n", want: ErrInvalidFrame},
		{name: "unknown command", input: `{"v":1,"type":"restart","spawn_id":"` + codecTestSpawnID + `","reason":"maestro_stop"}` + "\n", want: ErrInvalidFrame},
		{name: "missing field", input: `{"v":1,"type":"shutdown","spawn_id":"` + codecTestSpawnID + `"}` + "\n", want: ErrInvalidFrame},
		{name: "invalid identity", input: `{"v":1,"type":"shutdown","spawn_id":"BAD","reason":"maestro_stop"}` + "\n", want: ErrInvalidFrame},
		{name: "oversized", input: strings.Repeat("x", MaxFrameSize) + "\n", want: ErrFrameTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewCommandDecoder(strings.NewReader(test.input)).Decode()
			if !errors.Is(err, test.want) {
				t.Fatalf("Decode() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestEventDecoderRejectsMissingSequenceAndInvalidReadySequence(t *testing.T) {
	inputs := []string{
		`{"v":1,"type":"ready","spawn_id":"` + codecTestSpawnID + `"}` + "\n",
		`{"v":1,"type":"ready","spawn_id":"` + codecTestSpawnID + `","seq":1}` + "\n",
	}
	for _, input := range inputs {
		if _, err := NewEventDecoder(strings.NewReader(input)).Decode(); !errors.Is(err, ErrInvalidFrame) {
			t.Fatalf("Decode() error = %v, want ErrInvalidFrame", err)
		}
	}
}

func TestDecodersRequireExactCaseSensitiveFieldNames(t *testing.T) {
	commandFrames := []string{
		`{"V":1,"type":"shutdown","spawn_id":"` + codecTestSpawnID + `","reason":"maestro_stop"}` + "\n",
		`{"v":1,"TYPE":"shutdown","spawn_id":"` + codecTestSpawnID + `","reason":"maestro_stop"}` + "\n",
		`{"v":1,"type":"shutdown","SPAWN_ID":"` + codecTestSpawnID + `","reason":"maestro_stop"}` + "\n",
	}
	for _, frame := range commandFrames {
		if _, err := NewCommandDecoder(strings.NewReader(frame)).Decode(); !errors.Is(err, ErrInvalidFrame) {
			t.Fatalf("command Decode() error = %v, want ErrInvalidFrame for %s", err, frame)
		}
	}

	eventFrames := []string{
		`{"V":1,"type":"ready","spawn_id":"` + codecTestSpawnID + `","seq":0}` + "\n",
		`{"v":1,"TYPE":"ready","spawn_id":"` + codecTestSpawnID + `","seq":0}` + "\n",
		`{"v":1,"type":"ready","SPAWN_ID":"` + codecTestSpawnID + `","seq":0}` + "\n",
	}
	for _, frame := range eventFrames {
		if _, err := NewEventDecoder(strings.NewReader(frame)).Decode(); !errors.Is(err, ErrInvalidFrame) {
			t.Fatalf("event Decode() error = %v, want ErrInvalidFrame for %s", err, frame)
		}
	}
}

func TestCommandDecoderDistinguishesCleanEOF(t *testing.T) {
	_, err := NewCommandDecoder(bytes.NewReader(nil)).Decode()
	if !errors.Is(err, io.EOF) {
		t.Fatalf("Decode() error = %v, want io.EOF", err)
	}
}

func TestEncodeEventRejectsInvalidEnvelopeBeforeWriting(t *testing.T) {
	var output bytes.Buffer
	err := EncodeEvent(&output, Event{Version: Version, Type: EventReady, SpawnID: "BAD", Seq: 0})
	if !errors.Is(err, ErrInvalidFrame) {
		t.Fatalf("EncodeEvent() error = %v, want ErrInvalidFrame", err)
	}
	if output.Len() != 0 {
		t.Fatalf("EncodeEvent() wrote %d bytes for invalid event", output.Len())
	}
}

func TestEncodeEventReportsShortWrite(t *testing.T) {
	err := EncodeEvent(shortWriter{}, Event{Version: Version, Type: EventReady, SpawnID: codecTestSpawnID, Seq: 0})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("EncodeEvent() error = %v, want io.ErrShortWrite", err)
	}
}

func TestDecoderAcceptsFrameAtExactLimit(t *testing.T) {
	prefix := `{"v":1,"type":"shutdown","spawn_id":"` + codecTestSpawnID + `","reason":"maestro_stop","padding":"`
	suffix := `"}` + "\n"
	frame := prefix + strings.Repeat("x", MaxFrameSize-len(prefix)-len(suffix)) + suffix
	if len(frame) != MaxFrameSize {
		t.Fatalf("fixture length = %d, want %d", len(frame), MaxFrameSize)
	}
	if _, err := NewCommandDecoder(strings.NewReader(frame)).Decode(); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
}

func TestDecoderRejectsFrameAtLimitWithoutNewline(t *testing.T) {
	_, err := NewCommandDecoder(strings.NewReader(strings.Repeat("x", MaxFrameSize))).Decode()
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("Decode() error = %v, want ErrFrameTooLarge", err)
	}
}

type shortWriter struct{}

func (shortWriter) Write(data []byte) (int, error) {
	return len(data) - 1, nil
}
