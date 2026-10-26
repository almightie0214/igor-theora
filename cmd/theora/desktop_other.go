//go:build !windows

package main

func desktopConsole() (uint32, error) { return 0, errBrowserPlatform }

func desktopHide() error { return errBrowserPlatform }

func desktopNotice(string) error { return errBrowserPlatform }

func desktopGitGuide(string, chan<- func() error) (bool, error) {
	return false, errBrowserPlatform
}

func desktopTray(func() trayMenu, func(int, string)) (func() error, <-chan error, error) {
	return func() error { return nil }, nil, nil
}
