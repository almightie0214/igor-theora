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

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

func main() {
	theora.HandleElevation()
	home, err := config.InstalledHome()
	if err == nil {
		err = os.Setenv("THEORA_HOME", home)
	}
	if err != nil {
		dialog("theora-app.exe를 홈의 bin 폴더에 두세요.\n"+err.Error(), windows.MB_ICONERROR)
		os.Exit(1)
	}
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
	lines                              []theora.DesktopLine
	notices                            chan<- theora.DesktopEvent
	redraw                             chan struct{}
	inbox                              inbox
	failure                            *application.WebviewWindow
	retry                              func()
	children                           map[application.Window]bool
	target                             string
	busy                               bool
	finished                           atomic.Bool
	closing                            atomic.Bool
	actions                            chan func()
	ready                              chan struct{}
	cycles                             int
	failed                             error
}

var measuring bool

func run(args []string) error {
	flags := flag.NewFlagSet("theora-app", flag.ContinueOnError)
	d := &desktop{actions: make(chan func(), 64), redraw: make(chan struct{}, 1), children: map[application.Window]bool{}}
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
		d.ready = make(chan struct{}, 1)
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
	secrets, err := config.SecretsDir(profile)
	if err != nil {
		return err
	}
	if err = fileio.EnsurePrivateDirectory(secrets); err != nil {
		return err
	}
	d.app = application.New(application.Options{
		Name:              d.id,
		Windows:           application.WindowsOptions{DisableQuitOnLastWindowClosed: true, WebviewUserDataPath: filepath.Join(secrets, "webview2", d.id)},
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
	d.notices = notify

	d.app.Event.OnApplicationEvent(events.Windows.ApplicationStarted, func(*application.ApplicationEvent) {
		d.connect()
		if *interval > 0 {
			go d.observe(*interval)
		}
		for {
			select {
			case <-d.redraw:
				d.flush()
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

func (d *desktop) connect() {
	session, err := theora.Connect(d.app.Context(), d.home, d.profile, d.addr)
	if err != nil {
		d.problem("콘솔을 시작할 수 없습니다", err, d.connect)
		return
	}
	d.session = session
	if err := d.load(); err != nil {
		d.report("error", err.Error())
	}
	go d.listen(session)
	d.open()
	if measuring && d.window != nil {
		go d.measure()
	}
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
	err := theora.StopHome(d.home, d.session, progress)
	if err != nil {
		if measuring {
			d.failed = errors.Join(d.failed, err)
			d.exit()
			return
		}
		d.closing.Store(false)
		if d.session != nil && d.session.Closed() {
			d.session = nil
			d.problem("콘솔 종료 후 정리 결과", err, nil)
			return
		}
		d.problem("종료 중 문제가 발생했습니다", err, d.quit)
		return
	}
	d.exit()
}
