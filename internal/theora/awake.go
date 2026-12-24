package theora

import (
	"context"
	"runtime"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// powerCheck is how often a PC kept awake only while plugged in is looked at for its cable.
const powerCheck = time.Minute

// keepAwake keeps the PC from falling asleep by itself while a conversation or a Task is at work, as the person chose.
// After a failure it says why and leaves the PC to its own settings until the console starts again.
func (a *consoleAPI) keepAwake(ctx context.Context) {
	runtime.LockOSThread() // Windows keeps awake for the thread that asked. The thread ends with this goroutine.
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	for {
		var look <-chan time.Time
		console, unread := config.ReadConsole(a.home)
		var err error
		want := unread == nil && console.Awake != "never" && a.atWork()
		if want && console.Awake == "power" {
			look, want = time.After(powerCheck), pluggedIn()
		}
		if want && release == nil {
			release, err = stayAwake(ctx, a.language().Say("작업 중인 대화나 Task가 있음"))
		} else if !want && release != nil {
			release()
			release = nil
		}
		if err != nil {
			if ctx.Err() == nil {
				a.output.report(lang.Textf("작업 중 PC가 잠들지 않게 하지 못함"), err)
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-a.workChanged:
		case <-look:
		}
	}
}

func (a *consoleAPI) atWork() bool {
	for _, at := range a.conversations.Attentions() {
		if at.State == "work" {
			return true
		}
	}
	return false
}

// checkAwake has keepAwake look again. One look to come covers every change until then.
func (a *consoleAPI) checkAwake() {
	select {
	case a.workChanged <- struct{}{}:
	default:
	}
}
