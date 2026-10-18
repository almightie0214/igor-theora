package main

import (
	"strings"
	"testing"
)

func caseConsoleAssetsOffline(t *testing.T) {
	t.Parallel()
	entries, err := consoleFiles.ReadDir("console")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no console assets")
	}
	for _, entry := range entries {

		if entry.IsDir() || entry.Name() == "elk.bundled.js" || entry.Name() == "elk-license.txt" {
			continue
		}
		text, err := readConsoleAsset(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		assertConsoleAssetOffline(t, entry.Name(), text)
	}
}

func assertConsoleAssetOffline(t *testing.T, name, text string) {
	lower := strings.ToLower(text)
	for _, banned := range []string{"http://", "https://", "@import"} {
		if strings.Contains(lower, banned) {
			t.Fatalf("%s contains %s", name, banned)
		}
	}
	if externalURLRef(name, text) {
		t.Fatalf("%s contains external url(", name)
	}
}

func externalURLRef(name, text string) bool {
	rest := strings.ToLower(text)

	if strings.HasSuffix(name, ".js") {
		rest = strings.ReplaceAll(rest, "new url(", "new url (")
	}
	for {
		at := strings.Index(rest, "url(")
		if at < 0 {
			return false
		}
		body := strings.TrimLeft(rest[at+4:], " \t\"'")
		if !strings.HasPrefix(body, "none") && !strings.HasPrefix(body, "#") {
			return true
		}
		rest = rest[at+4:]
	}
}

func mustConsoleAsset(t *testing.T, name string) string {
	text, err := readConsoleAsset(name)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func readConsoleAsset(name string) (string, error) {
	data, err := consoleFiles.ReadFile("console/" + name)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
