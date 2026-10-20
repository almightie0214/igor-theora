package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
)

// knownJSON retains raw values and only rewrites containers with removed keys.
func knownJSON(data []byte, typ reflect.Type, path string) ([]byte, []string, error) {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 {
		return data, nil, nil
	}
	var unknown []string
	if raw[0] == '[' && (typ.Kind() == reflect.Struct || typ.Kind() == reflect.Slice) {
		if typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		var entries []json.RawMessage
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, nil, err
		}
		values := make([][]byte, len(entries))
		for i, entry := range entries {
			next, paths, err := knownJSON(entry, typ, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, nil, err
			}
			values[i] = next
			unknown = append(unknown, paths...)
		}
		if len(unknown) > 0 {
			data = append(append([]byte{'['}, bytes.Join(values, []byte(","))...), ']')
		}
	} else if raw[0] == '{' && (typ.Kind() == reflect.Struct || typ.Kind() == reflect.Map) {
		return knownObject(data, typ, path)
	}
	sort.Strings(unknown)
	return data, unknown, nil
}

func knownObject(data []byte, typ reflect.Type, path string) ([]byte, []string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if _, err := decoder.Token(); err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	out.WriteByte('{')
	var unknown []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, nil, err
		}
		key := token.(string)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, nil, err
		}
		name := key
		if path != "" {
			name = path + "." + key
		}
		elem := jsonField(typ, key)
		if elem == nil {
			unknown = append(unknown, name)
			continue
		}
		next, paths, err := knownJSON(value, elem, name)
		if err != nil {
			return nil, nil, err
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		label, _ := json.Marshal(key)
		out.Write(label)
		out.WriteByte(':')
		out.Write(next)
		unknown = append(unknown, paths...)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, nil, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, nil, fmt.Errorf("config must contain exactly one JSON object")
	}
	out.WriteByte('}')
	if len(unknown) > 0 {
		data = out.Bytes()
	}
	sort.Strings(unknown)
	return data, unknown, nil
}

func jsonField(typ reflect.Type, key string) reflect.Type {
	if typ.Kind() == reflect.Map {
		return typ.Elem()
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "" {
			name = field.Name
		}
		if field.IsExported() && name != "-" && strings.EqualFold(name, key) {
			return field.Type
		}
	}
	return nil
}
