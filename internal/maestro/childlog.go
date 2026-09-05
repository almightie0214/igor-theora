package maestro

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
)

const maxLogLineSize = 64 * 1024
const maxLogExcerptSize = 1024

func drainChildLogs(reader io.Reader, sink io.Writer, logger *slog.Logger, child *childRecord) error {
	buffered := bufio.NewReaderSize(reader, maxLogLineSize+1)
	for {
		line, err := buffered.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			discardLogRemainder(buffered)
			logInvalidChildLine(logger, line, "oversized_line")
			continue
		}
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read bridge stderr: %w", err)
		}
		if len(line) > maxLogLineSize {
			logInvalidChildLine(logger, line, "oversized_line")
		} else if reason := invalidChildLogReason(line, err, child); reason != "" {
			logInvalidChildLine(logger, line, reason)
		} else if _, writeErr := sink.Write(line); writeErr != nil {
			return fmt.Errorf("pass through bridge stderr: %w", writeErr)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func discardLogRemainder(reader *bufio.Reader) {
	for {
		_, err := reader.ReadSlice('\n')
		if !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
	}
}

func invalidChildLogReason(line []byte, readErr error, child *childRecord) string {
	if errors.Is(readErr, io.EOF) || !bytes.HasSuffix(line, []byte{'\n'}) {
		return "unterminated_line"
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSuffix(line, []byte{'\n'}), &fields); err != nil || fields == nil {
		return "malformed_json"
	}
	for _, name := range []string{"time", "level", "component", "event", "pid", "spawn_id"} {
		value, ok := fields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return "missing_required_field"
		}
	}
	for _, name := range []string{"time", "level", "component", "event", "spawn_id"} {
		if !jsonString(fields[name]) {
			return "invalid_required_field"
		}
	}
	if !jsonStringEquals(fields["component"], "bridge") || !jsonStringEquals(fields["spawn_id"], child.spawnID) {
		return "identity_mismatch"
	}
	var pid int
	if err := json.Unmarshal(fields["pid"], &pid); err != nil || pid != child.pid {
		return "identity_mismatch"
	}
	return ""
}

func jsonString(encoded json.RawMessage) bool {
	var value string
	return json.Unmarshal(encoded, &value) == nil
}

func jsonStringEquals(encoded json.RawMessage, expected string) bool {
	var actual string
	return json.Unmarshal(encoded, &actual) == nil && actual == expected
}

func logInvalidChildLine(logger *slog.Logger, line []byte, reason string) {
	excerpt := line
	if len(excerpt) > maxLogExcerptSize {
		excerpt = excerpt[:maxLogExcerptSize]
	}
	logger.Warn("Bridge log rejected",
		"event", "bridge_log_invalid",
		"operation", "drain bridge stderr",
		"reason", reason,
		"excerpt", string(excerpt),
	)
}
