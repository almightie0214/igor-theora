package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

type changeHubKey struct{}

type changeNotice struct {
	Project string      `json:"project"`
	Tables  []string    `json:"tables"`
	Jev     *jevWarning `json:"jev,omitempty"`
}

// The startup callback stays fixed; the UI attaches its destination before serving, and other commands use the address file.
type changeHub struct {
	mu      sync.Mutex
	project string
	signals *consoleSignals
	sources consoleProjects
}

func (h *changeHub) commit(path string, tables []string) {
	project := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	h.mu.Lock()
	local := h.signals != nil
	h.mu.Unlock()
	if local {
		h.incoming(project, tables)
	} else {
		sendChange(project, tables)
	}
}

func (h *changeHub) incoming(project string, tables []string) {
	h.mu.Lock()
	signals := h.signals
	h.mu.Unlock()
	if signals != nil {
		signals.committed(project, tables)
	}
	h.receive(project, tables)
}

func (h *changeHub) receive(project string, tables []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if slices.Contains(tables, "projects") {
		// The list belongs to no project, and a signal may name a path a project just left, so every screen repaints.
		h.sources = consoleProjectSources(h.project)
		h.signals.notice(project, tables)
		for _, source := range h.sources.Sources {
			h.signals.screenChange(source.ID, tables)
		}
		h.signals.publish(1)
		return
	}
	root, err := engineRoot()
	home := err == nil && sameProjectPath(project, root)
	if home || slices.Contains(tables, "login") {
		var path string
		var pathErr error
		if !home {
			path, pathErr = consoleProjectPath(project)
		}
		for _, source := range h.sources.Sources {
			delivered := tables
			if !home && (pathErr != nil || source.Path != path) {
				delivered = []string{"login"}
			}
			h.signals.notice(source.Path, delivered)
			h.signals.screenChange(source.ID, delivered)
		}
		h.signals.publish(1)
		return
	}
	path, err := consoleProjectPath(project)
	if err != nil {
		return
	}
	h.projectChange(path, tables)
}

func (h *changeHub) projectChange(path string, tables []string) {
	for _, source := range h.sources.Sources {
		if source.Path != path {
			continue
		}
		h.signals.notice(path, tables)
		h.signals.screenChange(source.ID, tables)
		if slices.Contains(tables, "usage") {
			for _, peer := range h.sources.Sources {
				if peer.ID != source.ID {
					h.signals.screenChange(peer.ID, []string{"usage.pc"})
				}
			}
		}
		h.signals.publish(1)
		return
	}
}

func (s *consoleSignals) change(project string, tables []string) {
	if s.hub != nil {
		s.hub.receive(project, tables)
	} else {
		s.notice(project, tables)
		s.mu.Lock()
		for _, src := range s.screens {
			if src.source.Path == project {
				src.notice(tables)
			}
		}
		s.mu.Unlock()
		s.publish(1)
	}
}

func changeAddressPath() (string, error) {
	home, err := config.HomeDir()
	return filepath.Join(home, "ui-changes.addr"), err
}

func sendChange(project string, tables []string) {
	path, err := changeAddressPath()
	if err == nil {
		sendChangeNotice(path, changeNotice{Project: project, Tables: tables})
	}
}

func sendChangeNotice(path string, notice changeNotice) {
	data, err := fileio.ReadFile(path)
	if err != nil {
		return
	}
	conn, err := net.DialTimeout("tcp", strings.TrimSpace(string(data)), 200*time.Millisecond)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	_ = json.NewEncoder(conn).Encode(notice)
}

func openChangeHub(handle func(string, []string), judge func(jevWarning)) (func(), error) {
	path, err := changeAddressPath()
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	address := listener.Addr().String()
	if err := writeChangeAddress(path, address); err != nil {
		listener.Close()
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			readChanges(conn, handle, judge)
		}
	}()
	return func() {
		_ = listener.Close()
		<-done
		data, err := fileio.ReadFile(path)
		if err == nil && string(data) == address {
			_ = os.Remove(path)
		}
	}, nil
}

func writeChangeAddress(path, address string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(path, []byte(address), 0600)
}

func readChanges(conn net.Conn, handle func(string, []string), judge func(jevWarning)) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	reader := bufio.NewReaderSize(conn, 65537)
	for {
		line, err := reader.ReadSlice('\n')
		if err != nil {
			return
		}
		var notice changeNotice
		if len(line) > 65536 || decodeConsole(line, &notice) != nil {
			continue
		}
		if notice.Jev != nil {
			if judge != nil && notice.Jev.valid() {
				judge(*notice.Jev)
			}
			continue
		}
		if !filepath.IsAbs(notice.Project) || len(notice.Tables) == 0 || slices.Contains(notice.Tables, "") {
			continue
		}
		handle(notice.Project, notice.Tables)
	}
}

func startChangeHub(ctx context.Context, project string, signals *consoleSignals) (func(), error) {
	hub, _ := ctx.Value(changeHubKey{}).(*changeHub)
	if hub == nil {
		hub = &changeHub{}
	}
	hub.mu.Lock()
	hub.project, hub.signals, hub.sources = project, signals, consoleProjectSources(project)
	signals.hub = hub
	hub.mu.Unlock()
	return openChangeHub(hub.incoming, func(w jevWarning) {
		hub.mu.Lock()
		signals := hub.signals
		hub.mu.Unlock()
		if signals != nil {
			signals.judgeWarning(w)
		}
	})
}
