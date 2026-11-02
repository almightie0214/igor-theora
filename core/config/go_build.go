package config

import (
	"strconv"
	"strings"
)

const goModule = "github.com/almightie0214/igor-theora"

// IsTheoraModule reports whether go.mod content declares the Theora module.
func IsTheoraModule(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		words := strings.Fields(line)
		if len(words) >= 2 && words[0] == "module" {
			module := words[1]
			if strings.HasPrefix(module, `"`) {
				module, _ = strconv.Unquote(module)
			}
			return module == goModule
		}
	}
	return false
}
