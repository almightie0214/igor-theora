package session

import (
	"encoding/json"
	"regexp"
	"slices"
)

var schemaValue = regexp.MustCompile(`^[a-zA-Z0-9_.:/-]{1,64}$`)

func externalSchema(source map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range source {
		switch k {
		case "properties":
			out[k] = schemaProperties(v)
		case "additionalProperties", "items":
			if obj, ok := v.(map[string]any); ok {
				out[k] = externalSchema(obj)
			} else if _, ok := v.(bool); ok && k == "additionalProperties" {
				out[k] = v
			}
		case "anyOf", "oneOf", "allOf":
			if list := schemaAlternatives(v); list != nil {
				out[k] = list
			}
		default:
			if schemaConstraint(k, v) {
				out[k] = v
			}
		}
	}
	props, _ := out["properties"].(map[string]any)
	if required, ok := source["required"].([]any); ok {
		names := []string{}
		for _, name := range required {
			if s, ok := name.(string); ok && props[s] != nil {
				names = append(names, s)
			}
		}
		out["required"] = names
	}
	return out
}

func schemaConstraint(k string, v any) bool {
	switch k {
	case "type":
		return validSchemaType(v) || validSchemaList(v, validSchemaType)
	case "enum":
		return validSchemaList(v, validSchemaValue)
	case "const":
		return validSchemaValue(v)
	case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "minLength", "maxLength", "minItems", "maxItems", "uniqueItems":
		switch v.(type) {
		case json.Number, bool:
			return true
		}
	}
	return false
}

func schemaProperties(v any) map[string]any {
	props, _ := v.(map[string]any)
	clean := map[string]any{}
	for name, value := range props {
		if child, ok := value.(map[string]any); ok && len(name) <= 64 && mcpName.MatchString(name) {
			clean[name] = externalSchema(child)
		}
	}
	return clean
}

func schemaAlternatives(v any) []map[string]any {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	clean := make([]map[string]any, 0, len(list))
	for _, value := range list {
		child, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		clean = append(clean, externalSchema(child))
	}
	return clean
}

func validSchemaList(v any, valid func(any) bool) bool {
	list, ok := v.([]any)
	return ok && !slices.ContainsFunc(list, func(item any) bool { return !valid(item) })
}

func validSchemaType(v any) bool {
	switch v {
	case "array", "boolean", "integer", "null", "number", "object", "string":
		return true
	}
	return false
}

func validSchemaValue(v any) bool {
	switch x := v.(type) {
	case nil, json.Number, bool:
		return true
	case string:
		return schemaValue.MatchString(x)
	}
	return false
}
