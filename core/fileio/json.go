package fileio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
)

// ReadJSON keeps the source available for diagnostics on individually validated members.
func ReadJSON(path string, dst any, strict bool) ([]byte, error) {
	data, err := ReadFile(path)
	if err != nil {
		return nil, err
	}
	return data, DecodeJSON(path, data, dst, strict)
}

// JSONMemberOffsets yields byte offsets into a previously validated JSON object.
func JSONMemberOffsets(object []byte) iter.Seq2[string, int64] {
	return func(yield func(string, int64) bool) {
		d := json.NewDecoder(bytes.NewReader(object))
		if first, _ := d.Token(); first != json.Delim('{') {
			return
		}
		for d.More() {
			token, _ := d.Token()
			var raw json.RawMessage
			_ = d.Decode(&raw)
			if !yield(token.(string), d.InputOffset()-int64(len(raw))) {
				return
			}
		}
	}
}

// DecodeJSON names the original document even when its bytes came from git.
func DecodeJSON(name string, data []byte, dst any, strict bool) error {
	var err error
	if strict && json.Valid(data) {
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		err = d.Decode(dst)
	} else {
		// Unmarshal also rejects trailing values and locates truncated input.
		err = json.Unmarshal(data, dst)
	}
	if err != nil {
		return lang.Errorf("%s: %w", JSONLocation(name, data, err), err)
	}
	return nil
}

// JSONLocation lets readers of secrets report a position with a fixed diagnostic.
func JSONLocation(name string, data []byte, err error) string {
	var offset int64
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		offset = syntax.Offset
	} else if field, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		offset = field.Offset
	} else {
		return name
	}
	before := data[:max(0, min(offset-1, int64(len(data))))]
	line := bytes.Count(before, []byte{'\n'}) + 1
	column := utf8.RuneCount(before[bytes.LastIndexByte(before, '\n')+1:]) + 1
	return fmt.Sprintf("%s:%d:%d", name, line, column)
}
