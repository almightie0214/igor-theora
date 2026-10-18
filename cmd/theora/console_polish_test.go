package main

import (
	"strings"
	"testing"
)

func TestConsoleClockFormat(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"index.html", "console.js", "views.js", "console.css"} {
		text := mustConsoleAsset(t, name)
		for _, excluded := range []string{"toLocaleTimeString", "toLocaleDateString", "new Date(value).toLocaleString", "Intl."} {
			if strings.Contains(text, excluded) {
				t.Fatalf("%s has locale-dependent time: %s", name, excluded)
			}
		}
	}
}
