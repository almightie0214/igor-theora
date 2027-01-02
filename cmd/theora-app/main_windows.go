package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

func main() {
	if err := theora.Main(run); err != nil {
		if measuring || len(os.Args) == 2 && os.Args[1] == "--quit" {
			log.Print(err.Error())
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
	connectionError   string
	portNotice        string
	app               *application.App
	tray              *application.SystemTray
	labelMenu         func()
	id, home, profile string
	port              theora.ConsolePort
	loaded            bool
	session           *theora.DesktopSession
	window            *application.WebviewWindow
	pages             *webPages
	secrets           string
	settings          config.Desktop
	errors            []appError
	errorID           int
	notices           chan<- theora.Notice
	redraw            chan struct{}
	inbox             inbox
	failure           *application.WebviewWindow
	retry             func()
	target            string
	repairing         string
	hotkey            string
	hotkeyError       string
	voiceHotkey       string
	voiceHotkeyError  string
	voiceToggle       bool
	badgeFailed       bool
	finished          atomic.Bool
	closing           atomic.Bool
	quitting          quitStatus
	update            *update // nil for an app from source
	shared            []byte  // what the other screens were last to show of it
	sharing           chan sharedUpdate
	actions           chan func()
	ready             chan struct{}
	cycles            int
	failed            error
}

var measuring bool

func run(args []string) error {
	flags := flag.NewFlagSet("theora-app", flag.ContinueOnError)
	quit := flags.Bool("quit", false, lang.Say("이 홈의 앱과 서버 끝내기"))
	d := &desktop{actions: make(chan func(), 64), redraw: make(chan struct{}, 1), sharing: make(chan sharedUpdate, 1)}
	theora.ConsolePortFlag(flags, &d.port)
	interval := flags.Duration("observe", 0, lang.Say("열린 창과 서버의 메모리 측정 간격"))
	flags.IntVar(&d.cycles, "measure", 0, lang.Say("창 열기와 닫기 반복 횟수"))
	if len(args) == 1 && strings.EqualFold(args[0], "-Embedding") {
		args = nil
	}
	if path, ok := called(args); ok {
		d.target = path
		args = nil
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || d.cycles < 0 || *interval < 0 || d.cycles > 0 && *interval > 0 {
		return lang.Errorf("theora-app [--port N] [--measure N | --observe 1m]")
	}
	if *quit {
		return quitInstalled()
	}
	return d.start(*interval)
}

func (d *desktop) start(interval time.Duration) error {
	measuring = d.cycles > 0
	if measuring {
		d.ready = make(chan struct{}, 1)
	}
	if err := joinJob(); err != nil {
		return lang.Errorf("하위 프로그램을 함께 끝낼 수 없음 · %w", err)
	}
	home, profile, err := theora.Locate([]string{"console"})
	if err != nil {
		return err
	}
	d.home, d.profile = home, profile
	d.id = config.DesktopID(home)
	secrets, err := config.SecretsDir(profile)
	if err != nil {
		return err
	}
	if err = fileio.EnsurePrivateDirectory(secrets); err != nil {
		return err
	}
	d.secrets = secrets
	d.app = application.New(application.Options{
		Name: d.id,
		// The console asks a server of this computer too, for a picture whose address the model wrote.
		Windows:           application.WindowsOptions{DisableQuitOnLastWindowClosed: true, WebviewUserDataPath: filepath.Join(secrets, "webview2", d.id), AdditionalBrowserArgs: []string{browser.NoWindowsLogin}},
		SingleInstance:    &application.SingleInstanceOptions{UniqueID: d.id, OnSecondInstanceLaunch: func(s application.SecondInstanceData) { d.post(func() { d.again(s.Args[min(1, len(s.Args)):]) }) }},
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
				dialog(lang.Say("창을 열 수 없습니다. Microsoft Edge WebView2 런타임이 없다면 https://developer.microsoft.com/microsoft-edge/webview2/ 에서 설치하세요.\n%w", err), windows.MB_ICONERROR)
			} else {
				log.Print(err)
			}
		},
	})
	if err = d.serveQuit(); err != nil {
		return err
	}
	menu := d.app.Menu.New()
	open := menu.Add("").OnClick(func(*application.Context) { d.post(d.open) })
	browser := menu.Add("").OnClick(func(*application.Context) { d.post(d.browser) })
	quit := menu.Add("").OnClick(func(*application.Context) { d.post(d.quit) })
	d.labelMenu = func() {
		open.SetLabel(lang.Say("열기"))
		browser.SetLabel(lang.Say("브라우저로 열기"))
		quit.SetLabel(lang.Say("끝내기"))
	}
	d.labelMenu()
	d.tray = d.app.SystemTray.New().SetMenu(menu).OnClick(func() { d.post(d.open) })
	d.tray.SetTooltip("Theora")
	notify, finish := d.notifications()
	d.notices = notify

	d.app.Event.OnApplicationEvent(events.Windows.ApplicationStarted, func(*application.ApplicationEvent) {
		d.connect()
		d.watchUpdates()
		if interval > 0 {
			go d.observe(interval)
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
	session, err := theora.Connect(d.app.Context(), d.home, d.profile, d.port)
	if err != nil {
		d.problem(lang.Say("콘솔을 시작할 수 없습니다"), err, d.connect)
		return
	}
	d.session = session
	d.portNotice = ""
	if d.settings, err = config.ReadDesktop(d.home); err != nil {
		d.report(err)
	} else {
		d.startHotkey()
		d.startVoiceHotkey()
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
		d.publishQuit(line)
		if slow != nil {
			slow.Stop()
		}
		slow = time.AfterFunc(15*time.Second, func() {
			d.tray.SetTooltip(lang.Say("15초 동안 대기 단계 변화 없음 · %s", line))
		})
		d.tray.SetTooltip("Theora · " + line)
		d.showShutdown(line)
	}
	progress(lang.Say("실행 중인 Task 확인 중"))
	err := theora.StopHome(d.home, d.session, progress)
	if err != nil {
		d.showShutdown("")
		d.publishQuit("!" + err.Error())
		if measuring {
			d.failed = errors.Join(d.failed, err)
			d.exit()
			return
		}
		if d.session != nil && d.session.Closed() {
			d.session = nil
			d.problem(lang.Say("콘솔 종료 후 정리 결과"), err, nil)
			return
		}
		d.problem(lang.Say("종료 중 문제가 발생했습니다"), err, d.quit)
		return
	}
	d.publishQuit(".")
	d.exit()
}
