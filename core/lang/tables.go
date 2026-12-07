package lang

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
)

//go:embed */*.json
var tables embed.FS

// Korean is the source language, so it has no table.
func valid(code string) bool {
	if code == "ko" {
		return true
	}
	_, err := fs.Stat(tables, code+"/text.json")
	return err == nil
}

func table(code string) map[string]string {
	result := map[string]string{}
	if !valid(code) {
		return result
	}
	names, err := fs.Glob(tables, code+"/*.json")
	if err != nil {
		panic(err)
	}
	for _, name := range names {
		data, err := fs.ReadFile(tables, name)
		if err != nil {
			panic(err)
		}
		var area map[string]string
		if err := json.Unmarshal(data, &area); err != nil {
			panic(fmt.Errorf("language table %s: %w", name, err))
		}
		for id, text := range area {
			result[id] = text
		}
	}
	return result
}

func Text(code, id string) string {
	if text, ok := table(code)[id]; ok {
		return text
	}
	return id
}
