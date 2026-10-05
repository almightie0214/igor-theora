package bridgewire

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	// MaxFrameSize includes the terminating newline.
	MaxFrameSize = 64 * 1024

	EventRestartReady = "restart_ready"
	EventReady        = "ready"
	EventHeartbeat    = "heartbeat"
	EventStopping     = "stopping"
	EventStopped      = "stopped"

	CommandPrepareRestart = "prepare_restart"
	CommandShutdown       = "shutdown"
	ReasonMaestroStop     = "maestro_stop"
)

var (
	ErrInvalidFrame  = errors.New("invalid bridge protocol frame")
	ErrFrameTooLarge = errors.New("bridge protocol frame exceeds 64 KiB")
)

// Event is one Bridge-to-Maestro lifecycle frame.
type Event struct {
	Type    string `json:"type"`
	SpawnID string `json:"spawn_id"`
	Seq     uint64 `json:"seq"`
}

// Command is one Maestro-to-Bridge control frame.
type Command struct {
	Type    string `json:"type"`
	SpawnID string `json:"spawn_id"`
	Reason  string `json:"reason"`
}

// EventDecoder reads bounded newline-delimited lifecycle events.
type EventDecoder struct {
	frames *frameDecoder
}

// NewEventDecoder constructs a bounded event decoder.
func NewEventDecoder(reader io.Reader) *EventDecoder {
	return &EventDecoder{frames: newFrameDecoder(reader)}
}

// Decode reads and validates one event frame.
func (decoder *EventDecoder) Decode() (Event, error) {
	frame, err := decoder.frames.decode()
	if err != nil {
		return Event{}, err
	}
	fields, err := decodeObject(frame, "decode event")
	if err != nil {
		return Event{}, err
	}
	if len(fields) != 3 {
		return Event{}, invalidFrame("decode event", errors.New("unexpected fields"))
	}
	var event Event
	if err := decodeRequired(fields, "type", &event.Type); err != nil {
		return Event{}, invalidFrame("decode event", err)
	}
	if err := decodeRequired(fields, "spawn_id", &event.SpawnID); err != nil {
		return Event{}, invalidFrame("decode event", err)
	}
	if err := decodeRequired(fields, "seq", &event.Seq); err != nil {
		return Event{}, invalidFrame("decode event", err)
	}
	if err := validateEvent(event); err != nil {
		return Event{}, err
	}
	return event, nil
}

// CommandDecoder reads bounded newline-delimited control commands.
type CommandDecoder struct {
	frames *frameDecoder
}

// NewCommandDecoder constructs a bounded command decoder.
func NewCommandDecoder(reader io.Reader) *CommandDecoder {
	return &CommandDecoder{frames: newFrameDecoder(reader)}
}

// Decode reads and validates one command frame.
func (decoder *CommandDecoder) Decode() (Command, error) {
	frame, err := decoder.frames.decode()
	if err != nil {
		return Command{}, err
	}
	fields, err := decodeObject(frame, "decode command")
	if err != nil {
		return Command{}, err
	}
	if len(fields) != 3 {
		return Command{}, invalidFrame("decode command", errors.New("unexpected fields"))
	}
	var command Command
	if err := decodeRequired(fields, "type", &command.Type); err != nil {
		return Command{}, invalidFrame("decode command", err)
	}
	if err := decodeRequired(fields, "spawn_id", &command.SpawnID); err != nil {
		return Command{}, invalidFrame("decode command", err)
	}
	if err := decodeRequired(fields, "reason", &command.Reason); err != nil {
		return Command{}, invalidFrame("decode command", err)
	}
	if err := validateCommand(command); err != nil {
		return Command{}, err
	}
	return command, nil
}

// EncodeEvent validates and writes one complete event frame.
func EncodeEvent(writer io.Writer, event Event) error {
	if err := validateEvent(event); err != nil {
		return err
	}
	return encodeFrame(writer, event)
}

// EncodeCommand validates and writes one complete command frame.
func EncodeCommand(writer io.Writer, command Command) error {
	if err := validateCommand(command); err != nil {
		return err
	}
	return encodeFrame(writer, command)
}

type frameDecoder struct {
	reader *bufio.Reader
}

func newFrameDecoder(reader io.Reader) *frameDecoder {
	return &frameDecoder{reader: bufio.NewReaderSize(reader, MaxFrameSize+1)}
}

func (decoder *frameDecoder) decode() ([]byte, error) {
	frame, err := decoder.reader.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return nil, ErrFrameTooLarge
	}
	if errors.Is(err, io.EOF) {
		if len(frame) == 0 {
			return nil, io.EOF
		}
		if len(frame) >= MaxFrameSize {
			return nil, ErrFrameTooLarge
		}
		return nil, invalidFrame("read frame", errors.New("frame is not newline terminated"))
	}
	if err != nil {
		return nil, fmt.Errorf("read bridge protocol frame: %w", err)
	}
	if len(frame) > MaxFrameSize {
		return nil, ErrFrameTooLarge
	}
	return bytes.TrimSuffix(frame, []byte{'\n'}), nil
}

func decodeObject(frame []byte, operation string) (map[string]json.RawMessage, error) {
	if !json.Valid(frame) {
		return nil, invalidFrame(operation, errors.New("malformed JSON"))
	}
	decoder := json.NewDecoder(bytes.NewReader(frame))
	start, _ := decoder.Token() // json.Valid checked syntax and trailing data
	if start != json.Delim('{') {
		return nil, invalidFrame(operation, errors.New("frame must be a JSON object"))
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, invalidFrame(operation, err)
		}
		name := token.(string) // object keys in valid JSON are strings
		if _, exists := fields[name]; exists {
			return nil, invalidFrame(operation, fmt.Errorf("duplicate field %q", name))
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, invalidFrame(operation, err)
		}
		fields[name] = value
	}
	return fields, nil
}

func decodeRequired(fields map[string]json.RawMessage, name string, target any) error {
	value, ok := fields[name]
	if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
		return fmt.Errorf("required field %q is missing", name)
	}
	if err := json.Unmarshal(value, target); err != nil {
		return fmt.Errorf("decode field %q: %w", name, err)
	}
	return nil
}

func encodeFrame(writer io.Writer, value any) error {
	frame, err := json.Marshal(value)
	if err != nil {
		return invalidFrame("encode frame", err)
	}
	frame = append(frame, '\n')
	if len(frame) > MaxFrameSize {
		return ErrFrameTooLarge
	}
	written, err := writer.Write(frame)
	if err != nil {
		return fmt.Errorf("write bridge protocol frame: %w", err)
	}
	if written != len(frame) {
		return fmt.Errorf("write bridge protocol frame: %w", io.ErrShortWrite)
	}
	return nil
}

func validateEvent(event Event) error {
	if !ValidSpawnID(event.SpawnID) {
		return invalidFrame("validate event", errors.New("invalid spawn identity"))
	}
	switch event.Type {
	case EventReady:
		if event.Seq != 0 {
			return invalidFrame("validate event", errors.New("ready sequence must be zero"))
		}
	case EventRestartReady:
		if event.Seq == 0 {
			return invalidFrame("validate event", errors.New("restart_ready sequence must be nonzero"))
		}
	case EventHeartbeat, EventStopping, EventStopped:
	default:
		return invalidFrame("validate event", errors.New("unknown event type"))
	}
	return nil
}

func validateCommand(command Command) error {
	if command.Type != CommandShutdown && command.Type != CommandPrepareRestart {
		return invalidFrame("validate command", errors.New("unknown command type"))
	}
	if command.Reason != ReasonMaestroStop {
		return invalidFrame("validate command", errors.New("unknown shutdown reason"))
	}
	if !ValidSpawnID(command.SpawnID) {
		return invalidFrame("validate command", errors.New("invalid spawn identity"))
	}
	return nil
}

// ValidSpawnID reports whether a value is a control protocol spawn identity.
func ValidSpawnID(spawnID string) bool {
	if len(spawnID) != 32 {
		return false
	}
	for _, character := range spawnID {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

func invalidFrame(operation string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrInvalidFrame, operation, err)
}
