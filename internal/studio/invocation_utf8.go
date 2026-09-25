package studio

import (
	"reflect"
	"unicode/utf8"
)

// Validate the closed invocation value tree before encoding/json can replace
// malformed strings. Kind-based traversal also covers named strings and future
// fields; unsupported shapes fail closed rather than silently escaping the check.
func validInvocationUTF8(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return utf8.ValidString(v.String())
	case reflect.Pointer:
		return v.IsNil() || validInvocationUTF8(v.Elem())
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !validInvocationUTF8(v.Field(i)) {
				return false
			}
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return utf8.Valid(v.Bytes())
		}
		for i := 0; i < v.Len(); i++ {
			if !validInvocationUTF8(v.Index(i)) {
				return false
			}
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if !validInvocationUTF8(v.Index(i)) {
				return false
			}
		}
	case reflect.Int, reflect.Uint8, reflect.Uint64, reflect.Bool:
		return true
	default:
		return false
	}
	return true
}
