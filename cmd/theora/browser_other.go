//go:build !windows

package main

// A login window is a Windows only feature: the browser choice reads the Windows
// registry and only Chrome and Edge are handled (§3.2, §8.1).
func readBrowserProgID() (string, error) { return "", errBrowserPlatform }

func readBrowserAppPath(string) (string, error) { return "", errBrowserPlatform }
