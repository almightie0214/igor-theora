package theora

import (
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

func start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func openFileManager(path string) error { return openFolder(filepath.Dir(path)) }
func openFolder(path string) error      { return start("xdg-open", path) }
func openProgram(path string) error     { return start("xdg-open", path) }
func openAddress(href string) error     { return start("xdg-open", href) }

func openCommand(program string, args []string) error { return start(program, args...) }

func openText(path string) error {
	program := opener("text/plain")
	if program == "" {
		return lang.Errorf("글을 여는 프로그램이 정해져 있지 않음")
	}
	return start("gtk-launch", program, path)
}

// opener is the desktop file of the program for a kind of file, empty when there is none.
func opener(kind string) string {
	out, _ := exec.Command("xdg-mime", "query", "default", kind).Output()
	return strings.TrimSpace(string(out))
}

// Asking takes a few processes for each, so it is done once.
var editorOpeners = sync.OnceValue(func() map[string]bool {
	found := make([]bool, len(config.Editors))
	var asked sync.WaitGroup
	for i, e := range config.Editors {
		asked.Go(func() { found[i] = opener("x-scheme-handler/"+e.ID) != "" })
	}
	asked.Wait()
	openers := make(map[string]bool)
	for i, e := range config.Editors {
		openers[e.ID] = found[i]
	}
	return openers
})

func opensAddresses(scheme string) bool { return editorOpeners()[scheme] }
