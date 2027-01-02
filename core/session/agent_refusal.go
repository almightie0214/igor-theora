package session

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Compare spellings, not inodes: a rule may restrict the visible name of a
// link. Never clean away a parent traversal through a possible symlink.
func pathKey(dir, path string) string {
	name := filepath.ToSlash(path)
	if path == "" || name == "~" || strings.HasPrefix(name, "~/") || strings.Contains("/"+name+"/", "/../") {
		return path
	}
	if filepath.IsAbs(path) {
		path = filepath.Clean(path)
	} else if filepath.IsLocal(path) {
		path = filepath.Join(dir, path)
	} else {
		return path
	}
	return fileio.NormalizedPath(path)
}

// Resumed CLIs get only the new notice, not Theora's tool result. Identify
// the denied target without copying the payload or the contents of an edit.
func (d *DeniedCall) operation() string {
	var args struct{ Path, Command string }
	_ = json.Unmarshal([]byte(d.Call.Arguments), &args)
	return strings.TrimSpace(d.Tool + " " + cmp.Or(args.Path, args.Command))
}

// Only the continuation belongs to the CLI. Permission decisions are shared
// with direct calls and are made by the conversation.
type cliRefusals struct {
	last      *DeniedCall
	continued bool
}
