package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

func main() {
	theora.HandleElevation()
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "watch-console" || args[0] == "run") {
		home, profile, err := theora.Locate(args)
		if err == nil {
			err = theora.Command(context.Background(), args, home, profile, nil, io.Discard)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(args); err != nil {
		if measuring {
			log.Print(err)
		} else {
			dialog(err.Error(), windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

// Assign the GUI process itself before its first child. Windows owns the
// lifetime of this non-inheritable handle until process exit (including a crash).
func joinJob() error {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	_, err = windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err == nil {
		err = windows.AssignProcessToJobObject(h, windows.CurrentProcess())
	}
	if err != nil {
		windows.CloseHandle(h)
	}
	return err
}

func dialog(text string, style uint32) int32 {
	result, _ := windows.MessageBox(0, windows.StringToUTF16Ptr(strings.ReplaceAll(text, "\x00", " ")), windows.StringToUTF16Ptr("Theora"), style|windows.MB_SETFOREGROUND)
	return result
}

type desktop struct {
	app                                *application.App
	tray                               *application.SystemTray
	id, home, profile, addr, serverExe string
	registration                       string
	loaded                             bool
	session                            *theora.DesktopSession
	window                             *application.WebviewWindow
	settings                           preferences
	lines                              []string
	target                             string
	busy                               bool
	finished                           atomic.Bool
	closing                            atomic.Bool
	actions                            chan func()
	ready                              chan string
	cycles                             int
	failed                             error
}

var measuring bool

func run(args []string) error {
	flags := flag.NewFlagSet("theora-app", flag.ContinueOnError)
	d := &desktop{actions: make(chan func(), 64)}
	flags.StringVar(&d.addr, "addr", "127.0.0.1:7317", "콘솔 주소")
	interval := flags.Duration("observe", 0, "열린 창과 서버의 메모리 측정 간격")
	flags.IntVar(&d.cycles, "measure", 0, "창 열기와 닫기 반복 횟수")
	if len(args) == 1 && strings.EqualFold(args[0], "-Embedding") {
		args = nil
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || d.cycles < 0 || *interval < 0 || d.cycles > 0 && *interval > 0 {
		return errors.New("theora-app [--addr IP:PORT] [--measure N | --observe 1m]")
	}
	measuring = d.cycles > 0
	if measuring {
		d.ready = make(chan string, 8)
	}
	if err := joinJob(); err != nil {
		return fmt.Errorf("하위 프로그램을 함께 끝낼 수 없음 · %w", err)
	}
	home, profile, err := theora.Locate([]string{"console"})
	if err != nil {
		return err
	}
	d.home, d.profile = home, profile
	digest := sha256.Sum256([]byte(strings.ToLower(home)))
	d.id = fmt.Sprintf("Theora.Desktop.%x", digest[:8])
	d.app = application.New(application.Options{
		Name:              d.id,
		Windows:           application.WindowsOptions{DisableQuitOnLastWindowClosed: true, WebviewUserDataPath: filepath.Join(home, "data", "webview2")},
		SingleInstance:    &application.SingleInstanceOptions{UniqueID: d.id, OnSecondInstanceLaunch: func(application.SecondInstanceData) { d.post(d.open) }},
		RawMessageHandler: d.receive,
		ShouldQuit: func() bool {
			if d.finished.Load() {
				return true
			}
			d.post(d.quit)
			return false
		},
		ErrorHandler: func(err error) {
			if _, fatal := errors.AsType[*application.FatalError](err); fatal {
				dialog("창을 열 수 없습니다. Microsoft Edge WebView2 런타임이 없다면 https://developer.microsoft.com/microsoft-edge/webview2/ 에서 설치하세요.\n"+err.Error(), windows.MB_ICONERROR)
			} else {
				log.Print(err)
			}
		},
	})
	menu := d.app.Menu.New()
	menu.Add("열기").OnClick(func(*application.Context) { d.post(d.open) })
	menu.Add("브라우저로 열기").OnClick(func(*application.Context) { d.post(d.browser) })
	menu.Add("끝내기").OnClick(func(*application.Context) { d.post(d.quit) })
	d.tray = d.app.SystemTray.New().SetMenu(menu).OnClick(func() { d.post(d.open) })
	d.tray.SetTooltip("Theora")
	notify, finish := d.notifications()

	d.app.Event.OnApplicationEvent(events.Windows.ApplicationStarted, func(*application.ApplicationEvent) {
		d.connect(notify)
		if *interval > 0 {
			go d.observe(*interval)
		}
		for {
			select {
			case action := <-d.actions:
				action()
			case <-d.app.Context().Done():
				return
			}
		}
	})
	err = d.app.Run()
	finish()
	return errors.Join(err, d.failed)
}

func (d *desktop) post(f func()) {
	select {
	case d.actions <- f:
	case <-d.app.Context().Done():
	}
}

func (d *desktop) connect(notify chan<- theora.DesktopEvent) {
	for {
		session, err := theora.Connect(d.app.Context(), d.home, d.profile, d.addr)
		if err == nil {
			d.session = session
			if err := d.load(); err != nil {
				d.report(err.Error())
			}
			d.open()
			go d.listen(session, notify)
			if measuring {
				go d.measure()
			}
			return
		}
		if measuring {
			d.failed = err
			d.exit()
			return
		}
		if dialog("콘솔을 시작할 수 없습니다.\n"+err.Error()+"\n원인을 해결한 뒤 다시 시도하세요.", windows.MB_RETRYCANCEL|windows.MB_ICONERROR) != 4 {
			d.exit()
			return
		}
	}
}

func (d *desktop) listen(session *theora.DesktopSession, notify chan<- theora.DesktopEvent) {
	err := session.Listen(func(e theora.DesktopEvent) {
		if e.Executable != "" {
			d.post(func() { d.serverExe = e.Executable; d.render() })
		} else if e.Line != "" {
			d.post(func() { d.report(e.Line) })
		} else if notify != nil {
			select {
			case notify <- e:
			case <-d.app.Context().Done():
			}
		}
	})
	d.post(func() {
		if d.closing.Load() {
			return
		}
		d.session = nil
		if d.window != nil {
			w := d.window
			d.window = nil
			w.Close()
		}
		if measuring {
			d.failed = err
			d.quit()
			return
		}
		if dialog("콘솔 연결이 끊겼습니다. 서버가 종료되었거나 연결을 닫았습니다.\n"+err.Error()+"\n다시 시도하면 이 홈의 콘솔을 연결하거나 시작합니다.", windows.MB_RETRYCANCEL|windows.MB_ICONWARNING) == 4 {
			d.connect(notify)
		} else {
			d.quit()
		}
	})
}

func (d *desktop) exit() {
	d.finished.Store(true)
	d.app.Quit()
}

func (d *desktop) quit() {
	if !d.closing.CompareAndSwap(false, true) {
		return
	}
	if d.window != nil {
		d.remember(d.window)
	}
	var last string
	var slow *time.Timer
	defer func() {
		if slow != nil {
			slow.Stop()
		}
	}()
	progress := func(line string) {
		if line == last {
			return
		}
		last = line
		if slow != nil {
			slow.Stop()
		}
		slow = time.AfterFunc(15*time.Second, func() {
			d.tray.SetTooltip("15초 동안 대기 단계 변화 없음 · " + line)
		})
		d.tray.SetTooltip("Theora · " + line)
		if d.window != nil {
			d.window.SetTitle("Theora · " + line)
		}
	}
	progress("실행 중인 Task 확인 중")
	for {
		err := theora.StopHome(d.home, d.session, progress)
		if err == nil {
			break
		}
		if measuring {
			d.failed = errors.Join(d.failed, err)
			break
		}
		if dialog("종료 실패 · "+err.Error(), windows.MB_RETRYCANCEL|windows.MB_ICONERROR) != 4 {
			d.closing.Store(false)
			return
		}
	}
	d.exit()
}
