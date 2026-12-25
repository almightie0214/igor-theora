package config

import (
	"embed"
	"io/fs"
	"os"
	"path"
)

//go:embed skills
var readySkills embed.FS

// ReadySkills names the skills that come with Theora. The person adds one to their own, and may change it there.
func ReadySkills() []string {
	entries, _ := readySkills.ReadDir("skills")
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// CopyReadySkill writes one into a folder that is not there yet.
func CopyReadySkill(name, dir string) error {
	files, err := fs.Sub(readySkills, path.Join("skills", name))
	if err != nil {
		return err
	}
	return os.CopyFS(dir, files)
}
