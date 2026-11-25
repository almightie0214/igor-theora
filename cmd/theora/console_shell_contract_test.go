//theora:reads web/index.html web/vite.config.ts web/package-lock.json web/public/** web/src/**/*.css web/src/main.tsx

package main

import (
	"io/fs"
	"path"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func caseConsoleAssetsOffline(t *testing.T) {
	testHome(t)
	t.Run("URLReferences", checkConsoleURLReferences)
	index, err := console.IndexBytes(consoleFiles)
	if err != nil {
		t.Fatal(err)
	}
	assertConsoleAssetOffline(t, "index.html", string(index))
	checked := 0
	err = fs.WalkDir(consoleFiles, "dist/assets", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Ext(name) != ".css" {
			return err
		}
		data, err := fs.ReadFile(consoleFiles, name)
		if err != nil {
			return err
		}
		assertConsoleAssetOffline(t, path.Base(name), string(data))
		checked++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no built console CSS assets")
	}
	caseConsoleBundleHashes(t)
}

func assertConsoleAssetOffline(t *testing.T, name, text string) {
	lower := strings.ToLower(text)
	for _, banned := range []string{"http://", "https://", "@import"} {
		if strings.Contains(lower, banned) {
			t.Fatalf("%s contains %s", name, banned)
		}
	}
	if externalURLRef(consoleFiles, name, text) {
		t.Fatalf("%s contains external url(", name)
	}
}

func externalURLRef(fsys fs.FS, name, text string) bool {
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
		if !strings.HasPrefix(body, "none") && !strings.HasPrefix(body, "#") && !console.AssetKnown(fsys, body) {
			return true
		}
		rest = tail
	}
}

func checkConsoleURLReferences(t *testing.T) {
	fake := fstest.MapFS{"dist/assets/app.js": {Data: []byte("js")}}
	for _, tc := range []struct {
		name, asset, text string
		external          bool
	}{
		{"JS identifier", "app.js", "goalIssueURL(repo, issue)", false},
		{"JS constructor", "app.js", "new URL(path, location.href)", false},
		{"CSS adjacent", "app.css", "background:url(https://x/a.png)", true},
		{"CSS quoted", "app.css", `background: url( "https://x" )`, true},
		{"fragment", "app.css", "url(#id)", false},
		{"none", "app.css", "url(none)", false},
		{"built asset", "app.css", "url(/assets/app.js)", false},
		{"JS independent URL", "app.js", "url(https://x)", true},
		{"unclosed", "app.css", "url(", true},
		{"after identifier", "app.js", "goalIssueURL(repo, issue);url(https://x)", true},
		{"hyphen boundary", "app.css", "-url(https://x)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := externalURLRef(fake, tc.asset, tc.text); got != tc.external {
				t.Fatalf("externalURLRef(%q, %q) = %t, want %t", tc.asset, tc.text, got, tc.external)
			}
		})
	}
}

func caseConsoleBundleHashes(t *testing.T) {
	base := fstest.MapFS{
		"dist/assets/app-1.js":  {Data: []byte("js")},
		"dist/assets/app-1.css": {Data: []byte("css")},
		"dist/index.html":       {Data: []byte("html")},
		"dist/.keep":            {Data: []byte{}},
	}
	page, style, err := console.Hashes(base)
	if err != nil || page == "" || style == "" {
		t.Fatalf("hashes: page=%q style=%q err=%v", page, style, err)
	}
	styled := cloneAssetFS(base)
	styled["dist/assets/app-1.css"] = &fstest.MapFile{Data: []byte("CSS")}
	pageStyled, styleStyled, err := console.Hashes(styled)
	if err != nil || pageStyled != page || styleStyled == style {
		t.Fatalf("style asset: page %s -> %s, style %s -> %s, err %v", page, pageStyled, style, styleStyled, err)
	}
	scripted := cloneAssetFS(base)
	scripted["dist/assets/app-1.js"] = &fstest.MapFile{Data: []byte("JS")}
	pageScript, styleScript, err := console.Hashes(scripted)
	if err != nil || pageScript == page || styleScript != style {
		t.Fatalf("js asset: page %s -> %s, style %s -> %s, err %v", page, pageScript, style, styleScript, err)
	}
	missingPage, missingStyle, err := console.Hashes(fstest.MapFS{"dist/.keep": {}})
	if err != nil || missingPage != "" || missingStyle != "" {
		t.Fatalf("missing build hashes: page=%q style=%q err=%v", missingPage, missingStyle, err)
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
