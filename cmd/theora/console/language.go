package console

import (
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/lang"
)

// IndexCSP permits only same-origin assets and scripts.
func IndexCSP() string { return "default-src 'self'" }

// LanguageModule is the /static/lang.js module: the current dictionary, the code and every language.
func LanguageModule(code string) []byte {
	table, _ := json.Marshal(lang.Table(code))
	value, _ := json.Marshal(code)
	languages, _ := json.Marshal(lang.Languages())
	return []byte("export const dictionary=" + string(table) + ";\nexport const langCode=" + string(value) + ";\nexport const languages=" + string(languages) + ";\nexport function t(id,...args){return (Object.hasOwn(dictionary,id)?dictionary[id]:id).replace(/\\{(\\d+)\\}/g,(match,n)=>args[n]===undefined?match:String(args[n]));}\n")
}
