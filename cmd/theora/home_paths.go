package main

import (
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
)

// Command startup validates the home through config.Load or its settings-free boundary.
func secretsDir() string {
	dir, err := config.SecretsDir()
	if err != nil {
		panic(err)
	}
	return dir
}

func secretsFileIn(name string) string {
	return filepath.Join(secretsDir(), name)
}
