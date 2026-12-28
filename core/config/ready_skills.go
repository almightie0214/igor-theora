package config

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/lang"
)

var readySkills = map[string]lang.Document{
	"debug":   lang.Load("skill-debug.md"),
	"wrap-up": lang.Load("skill-wrap-up.md"),
}

func ReadySkills() []string { return slices.Sorted(maps.Keys(readySkills)) }

// CopyReadySkill installs the selected translation once.
func CopyReadySkill(name, dir string) error {
	doc, ok := readySkills[name]
	if !ok {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, "SKILL.md"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = file.WriteString(doc.Text())
	return errors.Join(err, file.Close())
}
