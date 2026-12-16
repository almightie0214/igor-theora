package main

import (
	"context"
	"errors"
	"net/url"
	"runtime"
	"strings"

	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func (d *desktop) notifications() (chan<- theora.DesktopEvent, func()) {
	n := notifications.New()
	n.SetDisplayName("Theora")
	n.OnNotificationResponse(func(result notifications.NotificationResult) {
		d.post(func() {
			if result.Error != nil {
				d.report("error", result.Error.Error())
				return
			}
			path := result.Response.ID
			if strings.HasPrefix(path, "/c/") || strings.HasPrefix(path, "/task/") {
				d.target = path
				d.open()
			}
		})
	})
	if err := n.ServiceStartup(d.app.Context(), application.ServiceOptions{}); err != nil {
		d.report("error", "Windows 알림 준비 실패 · "+err.Error())
		return nil, func() {}
	}
	ctx, cancel := context.WithCancel(d.app.Context())
	queue := make(chan theora.DesktopEvent, 16)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-queue:
				path := "/task/" + url.PathEscape(e.Task)
				if e.Conversation != "" {
					path = "/c/" + url.PathEscape(e.Conversation)
				}
				body := map[string]string{"permission": "허락 기다림", "question": "답 기다림", "landing": e.Task + " 착륙", "stop": e.Task + " 멈춤"}[e.Kind]
				if err := n.SendNotification(notifications.NotificationOptions{ID: path, Title: "Theora", Body: body}); err != nil {
					d.post(func() { d.report("error", "Windows 알림 전송 실패 · "+err.Error()) })
				}
			}
		}
	}()
	return queue, func() {
		cancel()
		<-done
		if err := n.ServiceShutdown(); err != nil {
			d.failed = errors.Join(d.failed, err)
		}
	}
}
