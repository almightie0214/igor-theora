package main

import (
	"strings"
	"testing"
)

func TestConsoleDesignPreview(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	for _, forbidden := range []string{"createObjectURL", "toDataURL", "data:image/"} {
		if strings.Contains(d, forbidden) {
			t.Fatal("preview widens the URL/CSP contract", forbidden)
		}
	}
}
