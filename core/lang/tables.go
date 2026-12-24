// Package lang gives the text for the person in the chosen language. Korean is the source: it is
// the key of every table, and what the model and the records read whatever the choice.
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
)

//go:embed */text.json
var files embed.FS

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

// Say writes a Korean fmt format in l, with every error and Text among its values in l too. A sentence
// without a translation stays Korean.
func (l Language) Say(format string, args ...any) string {
	args = slices.Clone(args)
	for i, arg := range args {
		if inner, ok := arg.(error); ok {
			args[i] = l.Error(inner)
		}
	}
	if t, ok := tables()[l][format]; ok {
		format = t.Other
		if i := slices.IndexFunc(args, isInt); t.One != "" && i >= 0 && fmt.Sprint(args[i]) == "1" {
			format = t.One
		}
	}
	return fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), args...)
}

func isInt(v any) bool {
	switch v.(type) {
	case int, int64, uint16:
		return true
	}
	return false
}

// Text is a sentence whose reader is not known yet. The model and the records read its Korean; In puts
// it in the person's language.
type Text struct {
	format string
	args   []any
	korean error
}

func Textf(format string, args ...any) *Text {
	return &Text{format, args, fmt.Errorf(format, args...)}
}

// In is empty for no text.
func (t *Text) In(l Language) string {
	if t == nil {
		return ""
	}
	return l.Say(t.format, t.args...)
}

// With is the same sentence with other values in it.
func (t *Text) With(change func(any) any) *Text {
	args := make([]any, len(t.args))
	for i, arg := range t.args {
		args[i] = change(arg)
	}
	return Textf(t.format, args...)
}

func (t *Text) Error() string { return t.korean.Error() }
func (t *Text) Unwrap() error { return t.korean }

// Errorf is fmt.Errorf for an error a person reads: it reads in Korean, and Language.Error translates it.
func Errorf(format string, args ...any) error { return Textf(format, args...) }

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

// Error reads err in l, with every Text inside it translated.
func (l Language) Error(err error) string {
	if err == nil {
		return ""
	}
	if t, ok := err.(*Text); ok {
		return t.In(l)
	}
	text := err.Error()
	for _, inner := range unwrap(err) {
		text = strings.Replace(text, inner.Error(), l.Error(inner), 1)
	}
	return text
}

func unwrap(err error) []error {
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		return e.Unwrap()
	case interface{ Unwrap() error }:
		if inner := e.Unwrap(); inner != nil {
			return []error{inner}
		}
	}
	return nil
}
