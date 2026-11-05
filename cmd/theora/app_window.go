package main

import "net/url"

const (
	windowPosNoSize       uintptr = 0x01
	windowPosNoMove       uintptr = 0x02
	windowPosNoZOrder     uintptr = 0x04
	windowPosNoActivate   uintptr = 0x10
	windowPosFrameChanged uintptr = 0x20
)

func windowFrameChange(current *bool, want bool, setPos func(flags uintptr) error) error {
	if *current == want {
		return nil
	}
	*current = want
	if err := setPos(windowPosNoSize | windowPosNoMove | windowPosNoZOrder | windowPosNoActivate | windowPosFrameChanged); err != nil {
		*current = !want
		return err
	}
	return nil
}

func appWindowTarget(uri string) (inside, external bool) {
	u, err := url.Parse(uri)
	if err != nil {
		return false, false
	}
	inside = u.Scheme == "http" && u.Host == appHost
	return inside, !inside && (u.Scheme == "http" || u.Scheme == "https")
}

func appWindowCommand(source, message string, read error) (string, bool) {
	if read != nil {
		return "", false
	}
	u, err := url.Parse(source)
	inside, _ := appWindowTarget(source)
	if err != nil || !inside || !consoleShellPath(u.Path) {
		return "", false
	}
	switch message {
	case "titlebar", "minimize", "maximize", "close":
		return message, true
	}
	return "", false
}
