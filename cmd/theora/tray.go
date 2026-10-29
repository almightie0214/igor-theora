package main

import (
	"errors"

	"github.com/almightie0214/igor-theora/core/lang"
)

type trayMenu struct {
	labels        [3]string
	engineEnabled bool
	tooltip       string
	enginePath    string
}

func (c *consoleControl) trayMenu() trayMenu {
	language := lang.Current()
	m := trayMenu{labels: [3]string{lang.Text(language, "콘솔 열기"), lang.Text(language, "엔진 켜기"), lang.Text(language, "종료")}, tooltip: lang.Text(language, "Theora · 엔진 관측 오류")}
	state, err := c.engineState(c.ctx, c.home)
	if err != nil {
		return m
	}
	switch state["state"] {
	case "running":
		m.labels[1], m.tooltip, m.enginePath = lang.Text(language, "엔진 끄기"), lang.Text(language, "Theora · 엔진 켜짐"), "/engine/stop"
	case "stopped":
		m.tooltip, m.enginePath = lang.Text(language, "Theora · 엔진 꺼짐"), "/engine/start"
	default:
		return m
	}
	m.engineEnabled = true
	return m
}

func (c *consoleControl) traySelect(item int, enginePath string) {
	if !c.admitWork() {
		return
	}
	defer c.workWG.Done()
	if err := c.trayAction(item, enginePath); err != nil {
		c.logger.Warn("tray action failed", "item", item, "error", err)
	}
}

func (c *consoleControl) trayAction(item int, enginePath string) error {
	if item == 0 {
		return c.openApp()
	}
	if item != 1 && item != 2 {
		return nil
	}
	if item == 2 {
		enginePath = c.trayMenu().enginePath
	}
	if enginePath != "/engine/start" && enginePath != "/engine/stop" {
		return errors.New("tray engine observation unavailable")
	}
	target := consoleTarget{Path: c.home}
	if item == 1 || enginePath == "/engine/stop" {
		if _, _, err := c.processAction(c.ctx, enginePath, []byte("{}"), target); err != nil {
			return err
		}
	}
	if item == 2 {
		if _, _, err := c.processAction(c.ctx, "/ui/stop", []byte("{}"), target); err != nil {
			return err
		}
		select {
		case c.exit <- "":
		default:
		}
	}
	return nil
}
