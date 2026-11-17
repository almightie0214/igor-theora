package console

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html/template"

	"github.com/almightie0214/igor-theora/core/lang"
)

var importMapJSON = pageImportMap()
var indexCSP = "default-src 'self'; script-src 'self' 'sha256-" + importMapDigest() + "'"

func pageImportMap() string {
	imports := make(map[string]string)
	for _, name := range []string{"views.js", "design.js", "table.js", "execution.js", "theme.js", "gestures.js", "graph.js", "wa.js"} {
		address := "/static/" + name
		imports[address] = address + "?v=" + pageHash
	}
	data, _ := json.Marshal(struct {
		Imports map[string]string `json:"imports"`
	}{imports})
	return string(data)
}

func importMapDigest() string {
	digest := sha256.Sum256([]byte(importMapJSON))
	return base64.StdEncoding.EncodeToString(digest[:])
}

// IndexCSP permits only same-origin scripts and the embedded page's import map.
func IndexCSP() string { return indexCSP }

// LanguagePage renders the page template in one language.
func LanguagePage(data []byte, code string) ([]byte, error) {
	if hashError != nil {
		return nil, hashError
	}
	page, err := template.New("index").Funcs(template.FuncMap{"t": func(id string) string { return lang.Text(code, id) }}).Parse(string(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = page.Execute(&out, struct {
		Language, PageHash, StyleHash string
		ImportMap                     template.HTML
	}{code, pageHash, styleHash, template.HTML(`<script type="importmap">` + importMapJSON + `</script>`)})
	return out.Bytes(), err
}

// LanguageModule is the /static/lang.js module: the current dictionary, the code and every language.
func LanguageModule(code string) []byte {
	table, _ := json.Marshal(lang.Table(code))
	value, _ := json.Marshal(code)
	languages, _ := json.Marshal(lang.Languages())
	return []byte("export const dictionary=" + string(table) + ";\nexport const langCode=" + string(value) + ";\nexport const languages=" + string(languages) + ";\nexport function t(id,...args){return (Object.hasOwn(dictionary,id)?dictionary[id]:id).replace(/\\{(\\d+)\\}/g,(match,n)=>args[n]===undefined?match:String(args[n]));}\n")
}
