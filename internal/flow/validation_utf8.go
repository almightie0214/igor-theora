package flow

import (
	"fmt"
	"reflect"
	"unicode/utf8"
)

// validatePublishUTF8 runs before JSON encoding or receipt lookup: encoding/json
// replaces malformed strings, which would collapse distinct command identities
// and make SQL identity bytes disagree with immutable JSON definitions.
func validatePublishUTF8(c PublishCommand) error {
	return validateUTF8Value(reflect.ValueOf(c), "command")
}

// The publish contract is an acyclic typed value tree. Walking its fields also
// covers named string types and future string fields without a second field list.
func validateUTF8Value(v reflect.Value, path string) error {
	switch v.Kind() {
	case reflect.String:
		if !utf8.ValidString(v.String()) {
			return invalid(InvalidDefinition, path, "valid UTF-8 required")
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if err := validateUTF8Value(v.Field(i), path+"."+v.Type().Field(i).Name); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := validateUTF8Value(v.Index(i), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			return validateUTF8Value(v.Elem(), path)
		}
	}
	return nil
}
