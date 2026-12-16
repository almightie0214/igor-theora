package lang

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
)

//go:embed */text.json
var tables embed.FS

// Korean is the source language, so it has no table.
func valid(code string) bool {
	if code == "ko" {
		return true
	}
	_, err := fs.Stat(tables, code+"/text.json")
	return err == nil
}

func Text(code, id string) string {
	if code == "ko" {
		return id
	}
	name := code + "/text.json"
	data, err := tables.ReadFile(name)
	if err != nil {
		return id
	}
	var texts map[string]string
	if err := json.Unmarshal(data, &texts); err != nil {
		panic(fmt.Errorf("language table %s: %w", name, err))
	}
	if text, ok := texts[id]; ok {
		return text
	}
	return id
}
