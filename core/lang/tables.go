// Package lang formats messages in the language chosen for this process.
package lang

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

//go:embed */text.json */*.md
var files embed.FS

// Document holds the source and the available translations of one instruction file.
type Document map[Language]string

// Load requires the source at package initialization. Select the language only when reading.
func Load(name string) Document {
	doc := Document{}
	for l := range tables() {
		data, err := files.ReadFile(string(l) + "/" + name)
		if err != nil {
			if l == Korean {
				panic(err)
			}
			continue
		}
		doc[l] = string(data)
	}
	return doc
}

func (d Document) Text() string {
	if text, ok := d[Current()]; ok {
		return text
	}
	return d[Korean]
}

// Language is "ko" or the name of a table's folder.
type Language string

const Korean Language = "ko"

// form is one translation. One serves a sentence whose first number is 1; Other alone serves any.
type form struct{ One, Other string }

func (f *form) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &f.Other) == nil {
		return nil
	}
	type forms form
	return json.Unmarshal(data, (*forms)(f))
}

var tables = sync.OnceValue(func() map[Language]map[string]form {
	names, err := fs.Glob(files, "*/text.json")
	all := map[Language]map[string]form{Korean: nil}
	for _, name := range names {
		data, readErr := files.ReadFile(name)
		var table map[string]form
		if err = errors.Join(err, readErr, json.Unmarshal(data, &table)); err != nil {
			panic(fmt.Errorf("language table %s: %w", name, err))
		}
		all[Language(path.Dir(name))] = table
	}
	return all
})

// Languages lists the choices, the source first.
func Languages() []Language {
	var list []Language
	for l := range tables() {
		if l != Korean {
			list = append(list, l)
		}
	}
	slices.Sort(list)
	return append([]Language{Korean}, list...)
}

// Name is what the language calls itself.
func (l Language) Name() string { return l.Say("한국어") }

var chosen atomic.Pointer[Language]

// Set changes the language for subsequent messages in this process.
func Set(l Language) {
	if l == "" {
		l = Korean
	}
	if Current() != l {
		chosen.Store(&l)
	}
}

// Watch reports whether the selection changed, even if it changed back.
func Watch() func() bool {
	before := chosen.Load()
	return func() bool { return chosen.Load() != before }
}

func Current() Language {
	if p := chosen.Load(); p != nil {
		return *p
	}
	return Korean
}

func Say(format string, args ...any) string {
	return Current().Say(format, args...)
}

func (l Language) Say(format string, args ...any) string {
	return fmt.Sprintf(strings.ReplaceAll(l.format(format, args), "%w", "%v"), args...)
}

func (l Language) format(format string, args []any) string {
	if t, ok := tables()[l][format]; ok {
		format = t.Other
		if i := slices.IndexFunc(args, isInt); t.One != "" && i >= 0 && fmt.Sprint(args[i]) == "1" {
			format = t.One
		}
	}
	return format
}

func isInt(v any) bool {
	switch v.(type) {
	case int, int64, uint16:
		return true
	}
	return false
}

// Error retains the format and arguments for package errors created before startup
// and for reports that must omit private values.
type Error struct {
	format string
	args   []any
}

func Errorf(format string, args ...any) error {
	return &Error{format, slices.Clone(args)}
}

func (e *Error) Error() string { return e.Unwrap().Error() }

// Let fmt handle indexed and multiple %w verbs.
func (e *Error) Unwrap() error { return fmt.Errorf(Current().format(e.format, e.args), e.args...) }

func (e *Error) With(change func(any) any) string {
	args := make([]any, len(e.args))
	for i, arg := range e.args {
		args[i] = change(arg)
	}
	return Say(e.format, args...)
}

// List reads its errors on one line.
type List []error

func (list List) Error() string {
	texts := make([]string, len(list))
	for i, err := range list {
		texts[i] = err.Error()
	}
	return strings.Join(texts, " · ")
}
func (list List) Unwrap() []error { return list }
