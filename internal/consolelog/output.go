// Package consolelog presents validated structured logs on the operator console.
package consolelog

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mattn/go-isatty"
)

// Output selects readable console output for a terminal, and JSON for redirected
// output. THEORA_LOG_FORMAT=text/json overrides that selection. The caller must
// serialize writes and supply one complete JSON record per Write.
func Output(destination io.Writer) io.Writer {
	file, isFile := destination.(*os.File)
	terminal := isFile && isatty.IsTerminal(file.Fd())
	format := os.Getenv("THEORA_LOG_FORMAT")
	if format == "json" || (format != "text" && !terminal) {
		return destination
	}
	color := terminal && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	if color {
		color = enableColor(file)
	}
	return &consoleWriter{destination: destination, color: color}
}

type consoleWriter struct {
	destination io.Writer
	color       bool
}

func (writer *consoleWriter) Write(data []byte) (int, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return writer.writeLine(data, safeText(string(bytes.TrimSpace(data)))+"\n")
	}
	level := fieldString(fields, "level")
	if fieldString(fields, "event") == "bridge_heartbeat" && level == "INFO" {
		return len(data), nil
	}
	stamp := fieldString(fields, "time")
	if parsed, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
		stamp = parsed.Local().Format("15:04:05.000")
	}
	message := fieldString(fields, "msg")
	if message == "" {
		message = fieldString(fields, "event")
	}
	line := writer.paint("90", safeText(stamp)) + "  " + writer.paint(levelColor(level), safeText(level))
	line += "  " + writer.paint("36", "["+safeText(fieldString(fields, "component"))+"]")
	line += " " + safeText(message)
	if details := formatDetails(fields, level); details != "" {
		line += "  " + writer.paint("90", details)
	}
	return writer.writeLine(data, line+"\n")
}

func (writer *consoleWriter) writeLine(original []byte, line string) (int, error) {
	for len(line) > 0 {
		n, err := io.WriteString(writer.destination, line)
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, io.ErrShortWrite
		}
		line = line[n:]
	}
	return len(original), nil
}

func formatDetails(fields map[string]json.RawMessage, level string) string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		switch key {
		case "time", "level", "component", "msg":
			continue
		case "event", "pid", "spawn_id", "seq":
			if level == "INFO" {
				continue
			}
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	details := make([]string, 0, len(keys))
	for _, key := range keys {
		value := string(fields[key])
		var decoded string
		if json.Unmarshal(fields[key], &decoded) == nil {
			value = safeText(decoded)
			if strings.ContainsAny(value, " \t") {
				value = strconv.Quote(decoded)
			}
		}
		details = append(details, safeText(key)+"="+value)
	}
	return strings.Join(details, " ")
}

func fieldString(fields map[string]json.RawMessage, key string) string {
	var value string
	_ = json.Unmarshal(fields[key], &value)
	return value
}

// Escape terminal controls and embedded newlines from messages and attributes.
func safeText(value string) string {
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return strconv.Quote(value)
	}
	return value
}

func (writer *consoleWriter) paint(code, value string) string {
	if !writer.color {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

func levelColor(level string) string {
	switch level {
	case "ERROR":
		return "31"
	case "WARN":
		return "33"
	case "INFO":
		return "32"
	default:
		return "90"
	}
}
