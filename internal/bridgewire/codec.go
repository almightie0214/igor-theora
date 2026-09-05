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
	// Version is the only supported control protocol version.
	Version = 1
	// MaxFrameSize includes the terminating newline.
	MaxFrameSize = 64 * 1024

	EventReady     = "ready"
	EventHeartbeat = "heartbeat"
	EventStopping  = "stopping"
	EventStopped   = "stopped"

	CommandShutdown   = "shutdown"
	ReasonMaestroStop = "maestro_stop"
)

var (
	ErrInvalidFrame  = errors.New("invalid bridge protocol frame")
	ErrFrameTooLarge = errors.New("bridge protocol frame exceeds 64 KiB")
)

// Event is one Bridge-to-Maestro lifecycle frame.
type Event struct {
	Version int    `json:"v"`
	Type    string `json:"type"`
	SpawnID string `json:"spawn_id"`
	Seq     uint64 `json:"seq"`
}

// Command is one Maestro-to-Bridge control frame.
type Command struct {
	Version int    `json:"v"`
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
	var event Event
	if err := decodeRequired(fields, "v", &event.Version); err != nil {
		return Event{}, invalidFrame("decode event", err)
	}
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
	var command Command
	if err := decodeRequired(fields, "v", &command.Version); err != nil {
		return Command{}, invalidFrame("decode command", err)
	}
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
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(frame, &fields); err != nil {
		return nil, invalidFrame(operation, err)
	}
	if fields == nil {
		return nil, invalidFrame(operation, errors.New("frame must be a JSON object"))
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
	if event.Version != Version {
		return invalidFrame("validate event", errors.New("unsupported protocol version"))
	}
	if !ValidSpawnID(event.SpawnID) {
		return invalidFrame("validate event", errors.New("invalid spawn identity"))
	}
	switch event.Type {
	case EventReady:
		if event.Seq != 0 {
			return invalidFrame("validate event", errors.New("ready sequence must be zero"))
		}
	case EventHeartbeat, EventStopping, EventStopped:
	default:
		return invalidFrame("validate event", errors.New("unknown event type"))
	}
	return nil
}

func validateCommand(command Command) error {
	if command.Version != Version {
		return invalidFrame("validate command", errors.New("unsupported protocol version"))
	}
	if command.Type != CommandShutdown {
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

// ValidSpawnID reports whether a value is a protocol v1 spawn identity.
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
