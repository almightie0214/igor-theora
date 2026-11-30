package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

type rawObjectMember struct {
	key   string
	value json.RawMessage
}

func unknownKeys(data []byte, t reflect.Type) []string {
	var out []string
	collectUnknownKeys(data, t, "", &out)
	return out
}

func collectUnknownKeys(data []byte, t reflect.Type, prefix string, out *[]string) {
	t = indirectType(t)
	if t == nil {
		return
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return
	}
	switch trimmed[0] {
	case '{':
		collectUnknownObject(trimmed, t, prefix, out)
	case '[':
		collectUnknownArray(trimmed, t, prefix, out)
	}
}

func collectUnknownObject(data []byte, t reflect.Type, prefix string, out *[]string) {
	members, ok := decodeObjectMembers(data)
	if !ok {
		return
	}
	switch t.Kind() {
	case reflect.Struct:
		for _, member := range members {
			loc := joinKeyPath(prefix, member.key)
			field, found := structFieldByJSONName(t, member.key)
			if !found {
				*out = append(*out, loc)
				continue
			}
			collectUnknownKeys(member.value, field.Type, loc, out)
		}
	case reflect.Map:
		elem := t.Elem()
		for _, member := range members {
			collectUnknownKeys(member.value, elem, joinKeyPath(prefix, member.key), out)
		}
	}
}

func collectUnknownArray(data []byte, t reflect.Type, prefix string, out *[]string) {
	var elems []json.RawMessage
	if err := json.Unmarshal(data, &elems); err != nil {
		return
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		elem := t.Elem()
		for i, item := range elems {
			collectUnknownKeys(item, elem, fmt.Sprintf("%s[%d]", prefix, i), out)
		}
	case reflect.Struct:
		for i, item := range elems {
			trimmed := bytes.TrimSpace(item)
			if len(trimmed) > 0 && trimmed[0] == '{' {
				collectUnknownObject(trimmed, t, fmt.Sprintf("%s[%d]", prefix, i), out)
			}
		}
	}
}

func decodeObjectMembers(data []byte) ([]rawObjectMember, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	var members []rawObjectMember
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, false
		}
		key, ok := token.(string)
		if !ok {
			return nil, false
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, false
		}
		members = append(members, rawObjectMember{key: key, value: value})
	}
	return members, true
}

func structFieldByJSONName(t reflect.Type, key string) (reflect.StructField, bool) {
	t = indirectType(t)
	if t == nil || t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	var foldMatch reflect.StructField
	hasFold := false
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name, ok := jsonFieldName(field)
		if !ok {
			continue
		}
		if name == key {
			return field, true
		}
		if !hasFold && strings.EqualFold(name, key) {
			foldMatch = field
			hasFold = true
		}
	}
	return foldMatch, hasFold
}

func jsonFieldName(field reflect.StructField) (string, bool) {
	tag := field.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		return field.Name, true
	}
	return name, true
}

func indirectType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

func joinKeyPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}
