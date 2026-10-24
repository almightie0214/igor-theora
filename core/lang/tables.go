package lang

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed en/*.json ja/*.json zh-Hans/*.json zh-Hant/*.json
var tables embed.FS

func Name(code string) string {
	switch code {
	case "en":
		return "English"
	case "ja":
		return "日本語"
	case "zh-Hans":
		return "简体中文"
	case "zh-Hant":
		return "繁體中文"
	default:
		return "한국어"
	}
}

func Table(code string) map[string]string {
	result := map[string]string{}
	if !valid(code) || code == "ko" {
		return result
	}
	entries, err := tables.ReadDir(code)
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		data, err := tables.ReadFile(code + "/" + entry.Name())
		if err != nil {
			panic(err)
		}
		var area map[string]string
		if err := json.Unmarshal(data, &area); err != nil {
			panic(fmt.Errorf("language table %s/%s: %w", code, entry.Name(), err))
		}
		for id, text := range area {
			result[id] = text
		}
	}
	return result
}

func Text(code, id string) string {
	if text, ok := Table(code)[id]; ok {
		return text
	}
	return id
}

func All(id string) []string {
	result := []string{id}
	for _, code := range []string{"en", "ja", "zh-Hans", "zh-Hant"} {
		result = append(result, Text(code, id))
	}
	return result
}
