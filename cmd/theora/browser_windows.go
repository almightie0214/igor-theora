package main

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// The registry holds the default and installed browsers, and the standard library does not read it (§3.2).
const (
	userChoiceKey = `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`
	appPathKey    = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`
)

func readBrowserProgID() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, userChoiceKey, registry.QUERY_VALUE)
	if err != nil {
		return "", fmt.Errorf("read default browser: %w", err)
	}
	defer key.Close()
	value, _, err := key.GetStringValue("ProgId")
	if err != nil {
		return "", fmt.Errorf("read default browser: %w", err)
	}
	return value, nil
}

func readBrowserAppPath(name string) (string, error) {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		key, err := registry.OpenKey(root, appPathKey+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, readErr := key.GetStringValue("")
		key.Close()
		if readErr == nil && value != "" {
			return value, nil
		}
	}
	return "", fmt.Errorf("no installed browser named %s", name)
}
