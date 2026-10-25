//go:build !windows

package main

func desktopConsole() (uint32, error) { return 0, errBrowserPlatform }

func desktopHide() error { return errBrowserPlatform }

func desktopNotice(string) error { return errBrowserPlatform }
