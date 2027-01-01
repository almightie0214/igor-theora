package main

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// notify shows the notice unless the person has the console in front. The screens make its sound.
func (d *desktop) notify(n theora.Notice) {
	if d.notices == nil || !n.Always && d.inFront() {
		return
	}
	select {
	case d.notices <- n:
	default:
		d.report(lang.Errorf("Windows 알림 전송이 밀려 알림을 보내지 못했습니다."))
	}
}

func (d *desktop) inFront() bool {
	return d.window != nil && d.window.IsFocused()
}

func (d *desktop) notifications() (chan<- theora.Notice, func()) {
	n := notifications.New()
	n.SetDisplayName("Theora")
	n.OnNotificationResponse(func(result notifications.NotificationResult) {
		d.post(func() {
			if result.Error != nil {
				d.report(result.Error)
				return
			}
			path := result.Response.ID
			if path == updateNotice {
				if d.update != nil {
					d.update.Hidden = false
				}
				d.open()
				d.render()
			} else if path == "/now" || path == "/now/schedules" || strings.HasPrefix(path, "/c/") || strings.HasPrefix(path, "/task/") {
				d.target = path
				d.open()
			}
		})
	})
	if err := n.ServiceStartup(d.app.Context(), application.ServiceOptions{}); err != nil {
		d.report(lang.Errorf("Windows 알림 준비 실패 · %w", err))
		return nil, func() {}
	}
	ctx, cancel := context.WithCancel(d.app.Context())
	queue := make(chan theora.Notice, 16)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-queue:
				if err := n.SendNotification(notifications.NotificationOptions{ID: e.Path, Title: e.Title, Body: e.Body,
					Sound: &notifications.NotificationSound{Silent: true}}); err != nil {
					d.post(func() { d.report(lang.Errorf("Windows 알림 전송 실패 · %w", err)) })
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
