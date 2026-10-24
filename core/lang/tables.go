package lang

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed */name.txt */*.json
var tables embed.FS

type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func Languages() []Language { return languages(tables) }

func languages(fsys fs.FS) []Language {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		panic(err)
	}
	result := []Language{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := fs.ReadFile(fsys, entry.Name()+"/name.txt")
		if err != nil {
			panic(err)
		}
		value := Language{Code: entry.Name(), Name: strings.TrimSpace(string(data))}
		if value.Code == "ko" {
			result = append([]Language{value}, result...)
		} else {
			result = append(result, value)
		}
	}
	return result
}

func Name(code string) string {
	list := Languages()
	for _, language := range list {
		if language.Code == code {
			return language.Name
		}
	}
	return list[0].Name
}

func Table(code string) map[string]string { return table(tables, code) }

func table(fsys fs.FS, code string) map[string]string {
	result := map[string]string{}
	if !valid(fsys, code) || code == "ko" {
		return result
	}
	names, err := fs.Glob(fsys, code+"/*.json")
	if err != nil {
		panic(err)
	}
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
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
	if text, ok := Table(code)[id]; ok {
		return text
	}
	return id
}

func All(id string) []string { return all(tables, id) }

func all(fsys fs.FS, id string) []string {
	result := []string{}
	for _, language := range languages(fsys) {
		text, ok := table(fsys, language.Code)[id]
		if !ok {
			text = id
		}
		result = append(result, text)
	}
	return result
}
