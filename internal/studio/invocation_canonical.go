package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"reflect"
	"unicode/utf8"
)

// CanonicalInvocationRequest returns v1 canonical JSON and its SHA-256, not a
// wire-body digest. Object keys sort lexically; arrays and number lexemes retain
// meaning. Duplicate keys and trailing values are rejected, never last-wins.
func CanonicalInvocationRequest(r InvocationRequest) ([]byte, [32]byte, error) {
	if err := validateInvocationRequest(r); err != nil {
		return nil, [32]byte{}, err
	}
	return canonicalInvocation(r)
}

func CanonicalInvocationEvidence(r InvocationRequest, events []InvocationEvent) ([]byte, [32]byte, error) {
	if !validInvocationUTF8(reflect.ValueOf(r)) {
		return nil, [32]byte{}, ErrConflict
	}
	result, err := AssembleInvocation(r, events)
	if err != nil {
		return nil, [32]byte{}, err
	}
	return canonicalInvocation(struct {
		Version string            `json:"version"`
		Events  []InvocationEvent `json:"events"`
		Result  InvocationResult  `json:"result"`
	}{InvocationVersion, events, result})
}

func canonicalInvocation(v any) ([]byte, [32]byte, error) {
	if !validInvocationUTF8(reflect.ValueOf(v)) {
		return nil, [32]byte{}, ErrConflict
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, [32]byte{}, err
	}
	raw, err = canonicalJSONObject(raw)
	return raw, sha256.Sum256(raw), err
}

func canonicalJSONObject(raw []byte) ([]byte, error) {
	if !utf8.Valid(raw) {
		return nil, ErrConflict
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	value, err := readInvocationJSON(d, 0)
	if err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, ErrConflict
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, ErrConflict
	}
	return json.Marshal(value)
}

func readInvocationJSON(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, ErrConflict
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		return readInvocationObject(d, depth+1)
	case '[':
		values := []any{}
		for d.More() {
			v, e := readInvocationJSON(d, depth+1)
			if e != nil {
				return nil, e
			}
			values = append(values, v)
		}
		end, e := d.Token()
		if e != nil || end != json.Delim(']') {
			return nil, ErrConflict
		}
		return values, nil
	default:
		return nil, ErrConflict
	}
}

func readInvocationObject(d *json.Decoder, depth int) (any, error) {
	values := map[string]any{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok {
			return nil, ErrConflict
		}
		if _, exists := values[name]; exists {
			return nil, ErrConflict
		}
		value, err := readInvocationJSON(d, depth)
		if err != nil {
			return nil, err
		}
		values[name] = value
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return nil, ErrConflict
	}
	return values, nil
}
