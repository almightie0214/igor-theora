package store

import (
	_ "embed"
	"regexp"
	"strings"
	"sync"
)

// The keys of the services people use here, known by how they start. The web reads the same file for the texts it shows whole.
//
//go:embed keys.txt
var keyPattern string

var keys = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(strings.TrimSpace(keyPattern)) })

// Keys finds the keys and tokens in a text, each from its first byte to the one after it.
func Keys(text string) (found [][]int) {
	for _, at := range keys().FindAllStringIndex(text, -1) {
		// A digit tells a key from a long name such as sk-some-long-name.
		if key := text[at[0]:at[1]]; strings.HasPrefix(key, "AKIA") || strings.ContainsAny(key, "0123456789") {
			found = append(found, at)
		}
	}
	return found
}

// HideKeys puts dots in place of the keys and tokens in a text.
func HideKeys(text string) string {
	var out strings.Builder
	from := 0
	for _, at := range Keys(text) {
		out.WriteString(text[from:at[0]] + "••••••••")
		from = at[1]
	}
	return out.String() + text[from:]
}

// Line is a text as a list, a notice or a record shows it: one line, without its keys, and no longer than the limit.
func Line(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	// A key that starts in what stays is known within this, so the rest of a long text is not searched.
	if most := 8 << 10; len(text) > most {
		text = strings.ToValidUTF8(text[:most], "")
	}
	return Cut(HideKeys(text), limit)
}

// Cut makes one line of a text and ends it at the limit. Only what a person must see as it is keeps its keys this way.
func Cut(text string, limit int) string {
	one := []rune(strings.Join(strings.Fields(text), " "))
	if len(one) > limit {
		return string(one[:limit-1]) + "…"
	}
	return string(one)
}
