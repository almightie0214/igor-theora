package console

import (
	"bytes"
	"encoding/json"
	"html/template"

	"github.com/almightie0214/igor-theora/core/lang"
)

// LanguagePage renders the page template in one language.
func LanguagePage(data []byte, code string) ([]byte, error) {
	page, err := template.New("index").Funcs(template.FuncMap{"t": func(id string) string { return lang.Text(code, id) }}).Parse(string(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = page.Execute(&out, struct{ Language string }{code})
	return out.Bytes(), err
}

// LanguageModule is the /static/lang.js module: the current dictionary, the code and every language.
func LanguageModule(code string) []byte {
	table, _ := json.Marshal(lang.Table(code))
	value, _ := json.Marshal(code)
	languages, _ := json.Marshal(lang.Languages())
	return []byte("export const dictionary=" + string(table) + ";\nexport const langCode=" + string(value) + ";\nexport const languages=" + string(languages) + ";\nexport function t(id,...args){return (Object.hasOwn(dictionary,id)?dictionary[id]:id).replace(/\\{(\\d+)\\}/g,(match,n)=>args[n]===undefined?match:String(args[n]));}\n")
}
