package main

import (
	"regexp"
	"strings"
)

// The addresses other programs can open: a conversation or a Task, and a message in it. What follows a question mark
// is dropped, so no words from outside reach the message box.
var place = regexp.MustCompile(`^(?i:theora):/(/(?:c/C|task/T)-[0-9]+)(?:\?[^#]*)?(#item-[0-9]+)?$`)

// called tells whether Windows started the app for a theora: address, and what to open. Nothing opens for another
// address. Flags are not read then: a quote in the address could have put some behind it.
func called(args []string) (path string, ok bool) {
	if len(args) == 0 || !strings.HasPrefix(strings.ToLower(args[0]), "theora:") {
		return "", false
	}
	if at := place.FindStringSubmatch(args[0]); at != nil && len(args) == 1 {
		path = at[1] + at[2]
	}
	return path, true
}

// again takes the call when the app was already there.
func (d *desktop) again(args []string) {
	if path, _ := called(args); path != "" {
		d.target = path
	}
	d.open()
}
