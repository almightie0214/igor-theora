package config

import (
	"fmt"
	"os"
	"path/filepath"
)

func HomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate Theora home: %w", err)
	}
	return filepath.Join(home, ".theora"), nil
}

func SecretsIn(home string) string {
	return filepath.Join(home, "secrets")
}

func SecretsDir() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return SecretsIn(home), nil
}
