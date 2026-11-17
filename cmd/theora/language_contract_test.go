package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/lang"
)

func TestConsoleLanguage(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_, _, control, handler := writeConsole(t)
	other := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "other", Path: other}})
	var wakes []string
	control.wakeEngine = func(path, address string) { wakes = append(wakes, path) }
	for _, language := range lang.Languages() {
		code := language.Code
		out := consolePost(handler, "/settings/language", `{"language":"`+code+`"}`)
		if out.Code != 200 || lang.Read(home) != code {
			t.Fatal(code, out.Code, out.Body, lang.Read(home))
		}
		if !reflect.DeepEqual(wakes, []string{home}) {
			t.Fatal("language must wake the home engine once", wakes)
		}
		wakes = nil
		checkLanguageReads(t, handler, code)
	}
	consoleLanguageRefusals(t, handler, home, &wakes)
	if err := lang.Save(home, "ko"); err != nil {
		t.Fatal(err)
	}
	dir := consoleModuleDir(t, "console_language_test.mjs", "console_dom_fixture.mjs", "console_compose_fixture.mjs")
	module := strings.Replace(string(console.LanguageModule("ko")), "export const languages=", "const listedLanguages=", 1) + "\nexport const languages=[...listedLanguages.filter(({code})=>code!=='de'),{code:'de',name:'Extra & <Language>'}].sort((a,b)=>a.code===b.code?0:a.code==='ko'?-1:b.code==='ko'?1:a.code<b.code?-1:1);\n"
	writeTestFile(t, filepath.Join(dir, "console", "lang.js"), module)
	languageDetailFixture(t, dir, []byte(module))
	writeTestFile(t, filepath.Join(dir, "console", "lang-en.js"), string(console.LanguageModule("en")))
	index, err := console.LanguagePage([]byte(mustConsoleAsset(t, "index.html")), "ko")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "console", "index.html"), string(index))
	runConsoleBrowser(t, dir, "console_language_test.mjs")
}

func checkLanguageReads(t *testing.T, handler http.Handler, code string) {
	settings := languageGet(handler, "/api/settings")
	if settings.Code != 200 || !strings.Contains(settings.Body.String(), `"language":"`+code+`"`) {
		t.Fatal(settings.Code, settings.Body)
	}
	page := languageGet(handler, "/")
	if page.Code != 200 || !strings.Contains(page.Body.String(), `<html lang="`+code+`">`) {
		t.Fatal(page.Code, page.Body)
	}
	module := languageGet(handler, "/static/lang.js")
	if module.Code != 200 || module.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(module.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(module.Body.String(), `export const langCode="`+code+`"`) {
		t.Fatal(module.Code, module.Header(), module.Body)
	}
	_, list, found := strings.Cut(module.Body.String(), "export const languages=")
	list, _, _ = strings.Cut(list, ";\n")
	var languages []lang.Language
	if !found || json.Unmarshal([]byte(list), &languages) != nil || !reflect.DeepEqual(languages, lang.Languages()) {
		t.Fatal("module language list", module.Body)
	}
	if code == "en" && !strings.Contains(module.Body.String(), `"언어":"Language"`) {
		t.Fatal("module did not carry the current dictionary", module.Body)
	}
}

func languageGet(handler http.Handler, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest("GET", "http://127.0.0.1:1234"+path, nil)
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, request)
	return out
}

func consoleLanguageRefusals(t *testing.T, handler http.Handler, home string, wakes *[]string) {
	before := lang.Read(home)
	for _, body := range []string{`{}`, `{"language":"not-a-language"}`, `{"language":""}`, `{"language":null}`, `{"language":1}`, `{"language":"EN"}`, `{"language":"en","extra":true}`} {
		out := consolePost(handler, "/settings/language", body)
		if out.Code != 400 || lang.Read(home) != before || len(*wakes) != 0 {
			t.Fatal(body, out.Code, out.Body, *wakes)
		}
	}
	request := httptest.NewRequest("POST", "http://127.0.0.1:1234/settings/language", strings.NewReader(`{"language":"en"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, request)
	if out.Code != 403 || lang.Read(home) != before || len(*wakes) != 0 {
		t.Fatal("cross-site language write", out.Code, out.Body)
	}
	path := filepath.Join(home, ".theora", "language.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	out = consolePost(handler, "/settings/language", `{"language":"en"}`)
	if out.Code != 500 || len(*wakes) != 0 {
		t.Fatal("failed save must not signal success", out.Code, out.Body, *wakes)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

var languageConstantIDs = []string{
	string(errRunUpstreamIncomplete),
	projectUpstreamNoticeText,
}

func TestLanguageTables(t *testing.T) {
	testHome(t)
	ids := map[string]bool{}
	t.Run("SourceOwnership", checkLanguageSourceOwnership)
	if err := languageSourceIDs(filepath.Join("..", ".."), ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Fatal("no literal language calls found")
	}
	// Keys referenced through constants are invisible to the literal collector.
	for _, id := range languageConstantIDs {
		ids[id] = true
	}
	for _, language := range lang.Languages() {
		code := language.Code
		if code == "ko" {
			continue
		}
		table := lang.Table(code)
		for id := range ids {
			if table[id] == "" {
				t.Errorf("%s missing %q", code, id)
			}
		}
		for id, text := range table {
			if !reflect.DeepEqual(languageSlots(id), languageSlots(text)) {
				t.Errorf("%s %q: placeholder mismatch in %q", code, id, text)
			}
		}
	}
}

func languageSourceIDs(root string, ids map[string]bool) error {
	for _, dir := range []string{"core", "cmd/theora"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if path == filepath.Join(root, "cmd/theora/console/webawesome") {
					return fs.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				return languageGoIDs(path, ids)
			}
			if strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "index.html") {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				languageScriptIDs(string(data), ids)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkLanguageSourceOwnership(t *testing.T) {
	root := t.TempDir()
	for _, row := range []struct {
		path, text string
	}{
		{"core/example.go", `package sample; func sample() { lang.Text("en", "core") }`},
		{"cmd/theora/example.go", `package sample; func sample() { lang.All("console Go") }`},
		{"cmd/theora/console/wa.js", `t("WA adapter")`},
		{"cmd/theora/console/views.js.d/example.js", `t("console JS")`},
		{"cmd/theora/console/index.html", `{{t "console HTML"}}`},
		{"cmd/theora/console/webawesome-adapter/example.js", `t("neighbor")`},
		{"cmd/theora/console/other/webawesome/example.js", `t("nested same name")`},
		{"cmd/theora/webawesome/example.js", `t("outside console")`},
		{"cmd/theora/console/webawesome/3.4.0/example.js", `t("vendor JS")`},
		{"cmd/theora/console/webawesome/index.html", `{{t "vendor HTML"}}`},
		{"cmd/theora/console/webawesome/example.go", `not Go source`},
	} {
		writeTestFile(t, filepath.Join(root, row.path), row.text)
	}
	ids := map[string]bool{}
	if err := languageSourceIDs(root, ids); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"core": true, "console Go": true, "WA adapter": true, "console JS": true, "console HTML": true, "neighbor": true, "nested same name": true, "outside console": true}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("owned language IDs = %v, want %v", ids, want)
	}
}

func languageGoIDs(path string, ids map[string]bool) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return err
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		owner, ok := selector.X.(*ast.Ident)
		if !ok || owner.Name != "lang" {
			return true
		}
		index := 0
		switch selector.Sel.Name {
		case "Text":
			index = 1
		case "All":
		default:
			return true
		}
		if len(call.Args) > index {
			if literal, ok := call.Args[index].(*ast.BasicLit); ok && literal.Kind == token.STRING {
				id, err := strconv.Unquote(literal.Value)
				if err == nil {
					ids[id] = true
				}
			}
		}
		return true
	})
	return nil
}

func languageScriptIDs(text string, ids map[string]bool) {
	pattern := regexp.MustCompile(`\bt\(\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")`)
	for _, match := range pattern.FindAllStringSubmatch(text, -1) {
		literal := match[1]
		if literal[0] == '\'' {
			literal = `"` + strings.ReplaceAll(strings.ReplaceAll(literal[1:len(literal)-1], `\'`, `'`), `"`, `\"`) + `"`
		}
		if id, err := strconv.Unquote(literal); err == nil {
			ids[id] = true
		}
	}
	pattern = regexp.MustCompile(`\{\{t\s+("(?:[^"\\]|\\.)*")\}\}`)
	for _, match := range pattern.FindAllStringSubmatch(text, -1) {
		if id, err := strconv.Unquote(match[1]); err == nil {
			ids[id] = true
		}
	}
}

func languageSlots(text string) []string {
	js := regexp.MustCompile(`\{[0-9]+\}`).FindAllString(text, -1)
	sort.Strings(js)
	verbs := regexp.MustCompile(`%(?:\[[0-9]+\])?[+#\- 0]*(?:[0-9]+|\*)?(?:\.(?:[0-9]+|\*))?(?:\[[0-9]+\])?[a-zA-Z%]`).FindAllString(text, -1)
	for _, verb := range verbs {
		if verb != "%%" {
			js = append(js, verb)
		}
	}
	return js
}
