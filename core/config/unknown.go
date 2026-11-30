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

// unknownPairKeys names, per object-array item type, the members that identify the same item before and after a save.
var unknownPairKeys = map[reflect.Type][]string{
	reflect.TypeOf(Role{}):             {"provider", "model"},
	reflect.TypeOf(ModelServiceTier{}): {"id"},
}

// keepUnknown restores into next the prior members that t does not know, for saves that rewrite a whole value.
func keepUnknown(prior, next json.RawMessage, t reflect.Type) json.RawMessage {
	t = indirectType(t)
	p, n := jsonOpen(prior), jsonOpen(next)
	if t == nil || p == 0 || n == 0 {
		return next
	}
	switch t.Kind() {
	case reflect.Map:
		if p == '{' && n == '{' {
			return keepUnknownMap(prior, next, t.Elem())
		}
	case reflect.Struct:
		if _, paired := unknownPairKeys[t]; !paired && p == '{' && n == '{' {
			return keepUnknownObject(prior, next, t)
		}
		// An item type pairs by its keys whatever its shape: a single object is a one-item list.
		return keepUnknownList(prior, next, t, n == '{')
	case reflect.Slice, reflect.Array:
		return keepUnknownList(prior, next, indirectType(t.Elem()), n == '{')
	}
	return next
}

func keepUnknownObject(prior, next json.RawMessage, t reflect.Type) json.RawMessage {
	priorMembers, ok := decodeObjectMembers(prior)
	nextMembers, nextOK := decodeObjectMembers(next)
	if !ok || !nextOK {
		return next
	}
	out := make([]json.RawMessage, 0, len(nextMembers)+len(priorMembers))
	for _, member := range nextMembers {
		value := member.value
		if field, found := structFieldByJSONName(t, member.key); found {
			name, _ := jsonFieldName(field)
			if old, had := lastMember(priorMembers, t, name); had {
				value = keepUnknown(old, value, field.Type)
			}
		}
		out = append(out, rawMember(member.key, value))
	}
	for _, member := range priorMembers {
		if _, known := structFieldByJSONName(t, member.key); !known && !hasFoldedKey(nextMembers, member.key) {
			out = append(out, rawMember(member.key, member.value))
		}
	}
	return joinRaw('{', out, '}')
}

// Map keys are data: only entries present on both sides descend, so removed entries stay removed.
func keepUnknownMap(prior, next json.RawMessage, elem reflect.Type) json.RawMessage {
	priorMembers, ok := decodeObjectMembers(prior)
	nextMembers, nextOK := decodeObjectMembers(next)
	if !ok || !nextOK {
		return next
	}
	out := make([]json.RawMessage, 0, len(nextMembers))
	for _, member := range nextMembers {
		value := member.value
		for _, old := range priorMembers {
			if old.key == member.key {
				value = keepUnknown(old.value, member.value, elem)
			}
		}
		out = append(out, rawMember(member.key, value))
	}
	return joinRaw('{', out, '}')
}

func keepUnknownList(prior, next json.RawMessage, elem reflect.Type, single bool) json.RawMessage {
	keys, ok := unknownPairKeys[elem]
	if !ok {
		return next
	}
	merged := pairUnknownItems(arrayItems(prior), arrayItems(next), elem, keys)
	if single {
		return merged[0]
	}
	return joinRaw('[', merged, ']')
}

// Items with the same key values pair in order of appearance; unpaired prior items are dropped.
func pairUnknownItems(prior, next []json.RawMessage, t reflect.Type, keys []string) []json.RawMessage {
	byKey := make(map[string][]json.RawMessage)
	for _, item := range prior {
		if key, ok := itemPairKey(item, t, keys); ok {
			byKey[key] = append(byKey[key], item)
		}
	}
	out := make([]json.RawMessage, len(next))
	for i, item := range next {
		key, ok := itemPairKey(item, t, keys)
		if candidates := byKey[key]; ok && len(candidates) > 0 {
			item = keepUnknownObject(candidates[0], item, t)
			byKey[key] = candidates[1:]
		}
		out[i] = item
	}
	return out
}

func itemPairKey(item json.RawMessage, t reflect.Type, keys []string) (string, bool) {
	members, ok := decodeObjectMembers(item)
	if !ok {
		return "", false
	}
	parts := make([]string, len(keys))
	for i, key := range keys {
		if raw, found := lastMember(members, t, key); found {
			_ = json.Unmarshal(raw, &parts[i])
		}
	}
	return strings.Join(parts, "\x00"), true
}

// lastMember returns the member that encoding/json would decode last into t's field with JSON name name.
func lastMember(members []rawObjectMember, t reflect.Type, name string) (json.RawMessage, bool) {
	var value json.RawMessage
	found := false
	for _, member := range members {
		field, ok := structFieldByJSONName(t, member.key)
		if fieldName, _ := jsonFieldName(field); ok && fieldName == name {
			value, found = member.value, true
		}
	}
	return value, found
}

func hasFoldedKey(members []rawObjectMember, key string) bool {
	for _, member := range members {
		if strings.EqualFold(member.key, key) {
			return true
		}
	}
	return false
}

func arrayItems(data json.RawMessage) []json.RawMessage {
	if jsonOpen(data) == '{' {
		return []json.RawMessage{data}
	}
	var items []json.RawMessage
	_ = json.Unmarshal(data, &items)
	return items
}

func jsonOpen(data []byte) byte {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		return trimmed[0]
	}
	return 0
}

func rawMember(key string, value json.RawMessage) json.RawMessage {
	name, _ := json.Marshal(key)
	return append(append(name, ':'), value...)
}

// joinRaw keeps each item's bytes as they are; json.Marshal would compact and re-escape them.
func joinRaw(start byte, items []json.RawMessage, end byte) json.RawMessage {
	out := []byte{start}
	for i, item := range items {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, item...)
	}
	return append(out, end)
}
