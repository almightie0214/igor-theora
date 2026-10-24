package main

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Labels are storage keys; only the fixed parts are translated for display.
func quotaLabelText(label string) string {
	code := lang.Current()
	window, model, scoped := strings.Cut(label, " · ")
	text := lang.Text(code, window)
	if scoped {
		if model == "모델" {
			model = lang.Text(code, "모델")
		}
		text += " · " + model
	}
	return text
}
