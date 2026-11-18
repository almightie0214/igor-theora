package main

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func caseConsoleAssetsOffline(t *testing.T) {
	testHome(t)
	t.Run("URLReferences", checkConsoleURLReferences)
	entries, err := console.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no console assets")
	}
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			trimmed, ok := strings.CutSuffix(name, ".d")
			if !ok {
				continue
			}
			name = trimmed
		}
		if name == "elk.bundled.js" || name == "elk-license.txt" {
			continue
		}
		text, err := readConsoleAsset(name)
		if err != nil {
			t.Fatal(err)
		}
		assertConsoleAssetOffline(t, name, text)
		checked++
	}
	if checked == 0 {
		t.Fatal("no console assets")
	}
	caseConsoleBundleHashes(t)
}

func assertConsoleAssetOffline(t *testing.T, name, text string) {
	if strings.HasSuffix(name, ".svg") {
		text = strings.ReplaceAll(text, `xmlns="http://www.w3.org/2000/svg"`, "")
	}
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
		if at > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_$", rune(rest[at-1])) {
			rest = rest[at+4:]
			continue
		}
		body, tail, ok := strings.Cut(rest[at+4:], ")")
		if !ok {
			return true
		}
		body = strings.Trim(body, " \t\r\n\"'")
		if !strings.HasPrefix(body, "none") && !strings.HasPrefix(body, "#") && !console.StaticKnown(console.Files, body) {
			return true
		}
		rest = tail
	}
}

func checkConsoleURLReferences(t *testing.T) {
	for _, tc := range []struct {
		name, asset, text string
		external          bool
	}{
		{"JS identifier", "console.js", "goalIssueURL(repo, issue)", false},
		{"JS constructor", "console.js", "new URL(path, location.href)", false},
		{"CSS adjacent", "console.css", "background:url(https://x/a.png)", true},
		{"CSS quoted", "console.css", `background: url( "https://x" )`, true},
		{"fragment", "console.css", "url(#id)", false},
		{"none", "console.css", "url(none)", false},
		{"static asset", "console.css", "url(/static/console.js)", false},
		{"JS independent URL", "console.js", "url(https://x)", true},
		{"unclosed", "console.css", "url(", true},
		{"after identifier", "console.js", "goalIssueURL(repo, issue);url(https://x)", true},
		{"hyphen boundary", "console.css", "-url(https://x)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := externalURLRef(tc.asset, tc.text); got != tc.external {
				t.Fatalf("externalURLRef(%q, %q) = %t, want %t", tc.asset, tc.text, got, tc.external)
			}
		})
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
	data, err := console.AssetBytes(console.Files, name)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func caseConsoleBundleHashes(t *testing.T) {
	base := fstest.MapFS{
		"console.js.d/00-console.js":   {Data: []byte("js")},
		"console.css.d/00-console.css": {Data: []byte("css")},
		"index.html":                   {Data: []byte("html")},
	}
	page, style, err := console.Hashes(base)
	if err != nil {
		t.Fatal(err)
	}
	styled := cloneAssetFS(base)
	styled["console.css.d/00-console.css"] = &fstest.MapFile{Data: []byte("CSS")}
	pageStyled, styleStyled, err := console.Hashes(styled)
	if err != nil || pageStyled != page || styleStyled == style {
		t.Fatalf("style fragment: page %s -> %s, style %s -> %s, err %v", page, pageStyled, style, styleStyled, err)
	}
	scripted := cloneAssetFS(base)
	scripted["console.js.d/00-console.js"] = &fstest.MapFile{Data: []byte("JS")}
	pageScript, styleScript, err := console.Hashes(scripted)
	if err != nil || pageScript == page || styleScript != style {
		t.Fatalf("js fragment: page %s -> %s, style %s -> %s, err %v", page, pageScript, style, styleScript, err)
	}
}

func cloneAssetFS(src fstest.MapFS) fstest.MapFS {
	out := fstest.MapFS{}
	for name, file := range src {
		copied := *file
		out[name] = &copied
	}
	return out
}
