package studio

import (
	"encoding/json"
	"reflect"
	"strings"
)

// Struct decoding accepts case-folded aliases, while raw presence checks do not.
// Reject aliases of consumed fields; unknown provider metadata stays opaque.
func checkCodexJSONKeys(raw json.RawMessage, shape reflect.Type) error {
	switch shape.Kind() {
	case reflect.Struct:
		return checkCodexObjectKeys(raw, shape)
	case reflect.Slice:
		// RawMessage holds usage/private provider JSON, not typed fields.
		if shape.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var values []json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return ErrConflict
		}
		for _, value := range values {
			if err := checkCodexJSONKeys(value, shape.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkCodexObjectKeys(raw json.RawMessage, shape reflect.Type) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return ErrConflict
	}
	for key, value := range fields {
		for i := 0; i < shape.NumField(); i++ {
			field := shape.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "" || name == "-" || !strings.EqualFold(key, name) {
				continue
			}
			if key != name {
				return ErrConflict
			}
			if err := checkCodexJSONKeys(value, field.Type); err != nil {
				return err
			}
			break
		}
	}
	return nil
}
