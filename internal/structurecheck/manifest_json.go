package structurecheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

type jsonContainer struct {
	object       jsonObjectState
	expectsKey   bool
	expectsValue bool
}

type jsonObjectState map[string]struct{}

func validateManifestJSON(contents []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(contents))
	var stack []jsonContainer
	rootValues := 0
	for {
		value, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			if rootValues != 1 {
				return fmt.Errorf("manifest must contain one JSON value")
			}
			return nil
		}
		if err != nil {
			return err
		}
		if len(stack) == 0 {
			rootValues++
		}
		if delimiter, ok := value.(json.Delim); ok {
			stack, err = consumeDelimiter(stack, delimiter)
			if err != nil {
				return err
			}
			continue
		}
		if len(stack) == 0 {
			continue
		}
		current := &stack[len(stack)-1]
		if current.object != nil && current.expectsKey {
			key, ok := value.(string)
			if !ok {
				return fmt.Errorf("object key is not a string")
			}
			if _, duplicate := current.object[key]; duplicate {
				return fmt.Errorf("duplicate JSON key %q", key)
			}
			current.object[key] = struct{}{}
			current.expectsKey = false
			current.expectsValue = true
		} else {
			completeJSONValue(stack)
		}
	}
}

func validateCanonicalManifestKeys(contents []byte) error {
	var raw struct {
		Top     map[string]json.RawMessage   `json:"-"`
		Entries []map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(contents, &raw.Top); err != nil {
		return err
	}
	if err := validateKeys(raw.Top, "manifest", "schema_version policy_revision entries"); err != nil {
		return err
	}
	for _, key := range []string{"schema_version", "policy_revision", "entries"} {
		if _, ok := raw.Top[key]; !ok {
			return fmt.Errorf("required JSON key %q is missing from manifest", key)
		}
	}
	entries := raw.Top["entries"]
	if bytes.Equal(bytes.TrimSpace(entries), []byte("null")) {
		return fmt.Errorf("manifest entries must be an array")
	}
	if err := json.Unmarshal(entries, &raw.Entries); err != nil {
		return err
	}
	allowed := "path symbol kind metrics issue reason alternatives review_when"
	for index, entry := range raw.Entries {
		if err := validateKeys(entry, fmt.Sprintf("entry %d", index), allowed); err != nil {
			return err
		}
	}
	return nil
}

func validateKeys(values map[string]json.RawMessage, location, allowed string) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !containsWord(allowed, key) {
			return fmt.Errorf("non-canonical JSON key %q in %s", key, location)
		}
	}
	return nil
}

func containsWord(words, target string) bool {
	for _, word := range strings.Fields(words) {
		if word == target {
			return true
		}
	}
	return false
}

func consumeDelimiter(stack []jsonContainer, delimiter json.Delim) ([]jsonContainer, error) {
	switch delimiter {
	case '{':
		return append(stack, jsonContainer{object: make(jsonObjectState), expectsKey: true}), nil
	case '[':
		return append(stack, jsonContainer{}), nil
	case '}', ']':
		if len(stack) == 0 {
			return nil, fmt.Errorf("unexpected closing delimiter %q", delimiter)
		}
		current := stack[len(stack)-1]
		if (delimiter == '}' && current.object == nil) || (delimiter == ']' && current.object != nil) {
			return nil, fmt.Errorf("mismatched closing delimiter %q", delimiter)
		}
		stack = stack[:len(stack)-1]
		completeJSONValue(stack)
		return stack, nil
	default:
		return nil, fmt.Errorf("unsupported JSON delimiter %q", delimiter)
	}
}

func completeJSONValue(stack []jsonContainer) {
	if len(stack) == 0 {
		return
	}
	current := &stack[len(stack)-1]
	if current.object != nil && current.expectsValue {
		current.expectsValue = false
		current.expectsKey = true
	}
}
