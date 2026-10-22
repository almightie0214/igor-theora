package main

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// The default browser and installed browsers live in the registry, which the
// standard library does not read. That is the reason the browser choice is the
// one platform-specific part of the login (§3.2).
const (
	userChoiceKey = `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`
	appPathKey    = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`
)

// readBrowserProgID returns the https handler of the current user, which is
// ChromeHTML when Chrome is the default browser.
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

// readBrowserAppPath returns the executable an App Paths entry names, looking at
// the current user first and then at the machine.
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
