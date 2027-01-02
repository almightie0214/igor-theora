package theora

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/speech"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleAPI struct {
	voiceEngine            *speech.Engine
	voiceEngineMu          sync.Mutex
	speaker                *speech.Speaker
	loginMu                sync.Mutex
	login                  *accountLogin
	inApp                  bool
	codes                  loginCodes
	stop                   shutdown
	output                 *consoleOutput
	update                 appUpdate
	ctx                    context.Context
	conversations          *conversation.Engine
	streams                map[chan string]bool // true for a screen in the background, which hears only of new states
	db                     *store.Store
	addr, home, executable string
	profile                string
	mu                     sync.Mutex
	changed                chan struct{}
	watchErr               error // why the screens may be late, written by watch only
	transport              http.RoundTripper
	judgeProblems          judge.Problems
	providerClient         *http.Client
	retaining              map[string]*itemLock
	retentionErr           error
	unarchived             map[string]error // why those that were to be archived by themselves stay, guarded by mu
	unpacked               map[string]error // why archived ones are not compressed, guarded by mu
	packing                map[string]*packing
	packSlots              chan struct{}
	portErr                error
	rolesMu                sync.Mutex
	bindMu                 sync.Mutex            // the models of conversations are bound by one at a time
	rolesUnread            atomic.Bool           // theora.json could not be read when the models were last bound
	unsettled              atomic.Pointer[error] // why the lists that Theora writes could not be saved then
	consoleSettingsMu      sync.Mutex            // also from reading how long archives are kept until one is deleted
	wg                     sync.WaitGroup
	catalogMu              sync.Mutex
	catalogJobs            map[string]*catalogJob
	accountsMu             sync.Mutex
	mcpMu                  sync.Mutex
	skillsMu               sync.Mutex
	mcpTests               map[string]mcpTest
	mcpLogging, mcpStates  map[string]*mcpLoginWait
	lastPushFailure        *pushFailure
	notices                map[string]Notice             // what the phones were told of and still waits
	telling                map[string]context.CancelFunc // ends what tells of an item, used under the lock of the states only
	touched                time.Time                     // when the person last touched a screen
	moveMu                 sync.Mutex
	moved                  movedImport
	github                 gitHub
	workChanged            chan struct{} // work may have begun or ended, or how long the PC stays awake was chosen
}

const firstConsolePort = 7317

// An explicit zero requests an ephemeral port, distinct from the home default.
type ConsolePort struct {
	number   uint16
	explicit bool
	readErr  error
}

func ConsolePortFlag(flags *flag.FlagSet, port *ConsolePort) {
	flags.Func("port", lang.Say("측정·시험용 포트 `N` (0은 자동 배정). 생략하면 홈에 기억한 포트 또는 %d부터 빈 포트를 찾아 저장합니다. 지정하면 저장값을 읽거나 바꾸지 않습니다.", firstConsolePort), func(raw string) error {
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return lang.Errorf("포트는 0부터 65535까지의 십진수로 지정하세요")
		}
		*port = ConsolePort{number: uint16(n), explicit: true}
		return nil
	})
}

func consoleAddress(port uint16) string { return "127.0.0.1:" + strconv.Itoa(int(port)) }

func consoleCommand(ctx context.Context, home, profile string, args []string, client *http.Client) error {
	flags := flag.NewFlagSet("console", flag.ContinueOnError)
	var port ConsolePort
	ConsolePortFlag(flags, &port)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return lang.Errorf("사용법: theora console [--port N]")
	}
	return console(ctx, home, profile, port, client, os.Stderr, nil)
}

func console(ctx context.Context, home, profile string, port ConsolePort, client *http.Client, stderr io.Writer, ready chan<- uint16) (result error) {
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	defer func() {
		if db != nil {
			result = errors.Join(result, db.Close())
		}
	}()
	listener, release, err := listenConsole(home, &port)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	defer listener.Close()
	actual := listener.Addr().String()
	number := boundPort(listener)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	guard := startWatcher(exe)
	output := &consoleOutput{terminal: stderr, clients: make(map[chan DesktopEvent]bool), progress: make(chan string, 32)}

	api, token, closeAPI, err := consoleHandler(ctx, db, home, profile, actual, exe, client, output)
	if err != nil {
		return errors.Join(err, guard.abortStartup())
	}
	api.portErr = port.remember(home, number)
	api.inApp = ready != nil
	api.stop = newShutdown()
	server := http.Server{Handler: noFrameNavigation(api.authorize(token, api.routes())), ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	var wg sync.WaitGroup
	wg.Go(func() { err = server.Serve(listener); cancel() })
	api.announceConsole(ready, number, port.number)
	wg.Go(func() { api.supervise(ctx, guard, output) })
	select {
	case <-ctx.Done():
		output.startClosing()
	case <-api.stop.committed:
		output.startClosing()
		cancel()
	}
	var committed bool
	select {
	case <-api.stop.committed:
		committed = true
	default:
	}
	drained := make(chan error, 1)
	go func() {
		if committed {
			drained <- server.Shutdown(context.Background())
		} else {
			drained <- server.Close()
		}
	}()
	wg.Wait()
	closeAPI()
	failure, _ := api.conversations.CleanupStatus()
	guard.clean = failure == nil && !api.conversations.Cleaning()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	result = errors.Join(err, guard.stop(home, committed), output.closeError(), db.Close())
	db = nil
	result = api.stop.finish(result)
	return errors.Join(result, <-drained)
}

func (a *consoleAPI) announceConsole(ready chan<- uint16, number, previous uint16) {
	if ready == nil {
		fmt.Fprint(a.output.terminal, "console: ")
		writeLoginAddresses(a.output.terminal, "http://"+a.addr+a.codes.issue(), a.codes.issue())
	} else {
		ready <- number
	}
	if a.portErr != nil {
		a.output.failureNotice(a.portErr)
	}
	if previous != 0 && previous != number {
		notice := lang.Say("기억한 포트(%d)가 사용 중이거나 예약되어 폰 연결 포트가 바뀌었습니다. 새 포트(%d)로 연결하려면 이 PC에서 다음 명령을 실행하세요.\ntailscale serve --bg http://%s", previous, number, a.addr)
		fmt.Fprintln(a.output.terminal, notice)
		a.output.publish(DesktopEvent{PortNotice: notice})
	}
}

// consoleHandler binds the API to one home, user profile and listener. Close it before its store.
func consoleHandler(ctx context.Context, db *store.Store, home, profile, addr, executable string, client *http.Client, output *consoleOutput) (*consoleAPI, string, func(), error) {
	token, err := consoleToken(home)
	if err != nil {
		return nil, "", nil, err
	}
	seen, err := db.LastEventID()
	if err != nil {
		return nil, "", nil, err
	}
	var transport http.RoundTripper
	if client != nil {
		transport = client.Transport
	}
	api := &consoleAPI{output: output, db: db, home: home, executable: executable, profile: profile, addr: addr, changed: make(chan struct{}), streams: map[chan string]bool{}, notices: map[string]Notice{}, telling: map[string]context.CancelFunc{}, workChanged: make(chan struct{}, 1), transport: transport, providerClient: client}
	ctx, cancel := context.WithCancel(ctx)
	api.ctx = ctx
	if err := api.openConversations(ctx); err != nil {
		cancel()
		return nil, "", nil, err
	}
	api.voiceEngine = speech.NewEngine(ctx, home, executable, transport, api.settingsChanged)
	api.speaker = speech.NewSpeaker(ctx, home, executable, transport, api.settingsChanged)
	api.retaining, api.unarchived = make(map[string]*itemLock), map[string]error{}
	api.packing, api.unpacked, api.packSlots = map[string]*packing{}, map[string]error{}, packSlots()
	api.catalogJobs = make(map[string]*catalogJob)
	api.mcpTests, api.mcpLogging, api.mcpStates = map[string]mcpTest{}, map[string]*mcpLoginWait{}, map[string]*mcpLoginWait{}
	api.wg.Go(func() { api.watch(ctx, seen) })
	api.wg.Go(func() { api.keepAwake(ctx) })
	console, _ := config.ReadConsole(home) // the settings screen tells of a file that cannot be read
	api.conversations.SetDaily(console.Daily)
	return api, token, func() {
		api.catalogMu.Lock()
		cancel()
		api.catalogMu.Unlock()
		if err := errors.Join(api.voiceEngine.Close(), api.speaker.Close()); err != nil {
			api.output.failureNotice(err)
		}
		api.stopLogin()
		api.conversations.Close()
		if err := api.conversations.Desk.Close(); err != nil {
			api.output.failureNotice(err)
		}
		api.wg.Wait()
	}, nil
}

func boundPort(listener net.Listener) uint16 {
	return listener.Addr().(*net.TCPAddr).AddrPort().Port()
}

// Never overwrite settings we could not read. Persistence is optional for serving.
func (port ConsolePort) remember(home string, number uint16) error {
	if port.readErr != nil {
		return lang.Errorf("기억한 콘솔 포트를 읽지 못해 임시로 %d번을 사용합니다 · %w", number, port.readErr)
	}
	if !port.explicit && number != port.number {
		if err := config.SaveConsolePort(home, number); err != nil {
			return lang.Errorf("콘솔 포트 %d번을 저장하지 못했습니다 · %w", number, err)
		}
	}
	return nil
}

// The successful bind is the serving socket. Never probe and reopen a port.
func (port *ConsolePort) bind(home string) (net.Listener, error) {
	listen := func(n uint16) (net.Listener, error) {
		return net.Listen("tcp4", consoleAddress(n))
	}
	if port.explicit {
		return listen(port.number)
	}
	port.number, port.readErr = config.ReadConsolePort(home)
	if port.readErr != nil {
		port.number = 0
	}
	if port.number != 0 {
		l, err := listen(port.number)
		if err == nil || !portUnavailable(err) {
			return l, err
		}
	}
	for n := firstConsolePort; n <= 65535; n++ {
		if uint16(n) == port.number {
			continue
		}
		l, err := listen(uint16(n))
		if err == nil || !portUnavailable(err) {
			return l, err
		}
	}
	return nil, lang.Errorf("%d부터 65535까지 사용할 수 있는 콘솔 포트가 없습니다", firstConsolePort)
}

// Serialize competing startups until the actual port is published.
func listenConsole(home string, port *ConsolePort) (net.Listener, func() error, error) {
	path := filepath.Join(home, "data", "console.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if err := lockBarrier(f); err != nil {
		return nil, nil, err
	}
	// Closing f releases the publication lock after the port is written.
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if info.Size() == 0 {
		if _, err := f.WriteAt([]byte("\n"), 0); err != nil {
			return nil, nil, err
		}
	}
	release, held, err := fileio.TryLockFile(path)
	if err != nil {
		return nil, nil, err
	}
	if !held {
		published, err := readPort(path)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, alreadyRunning(published)
	}
	listener, err := port.bind(home)
	if err != nil {
		return nil, nil, errors.Join(err, release())
	}
	if err := publishPort(f, boundPort(listener)); err != nil {
		listener.Close()
		return nil, nil, errors.Join(err, release())
	}
	return listener, release, nil
}

// Byte zero is reserved for the live server's exclusive lock.
func readPort(path string) (uint16, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// One extra byte detects trailing data beyond the longest valid record.
	var data [len("65535\n") + 1]byte
	n, err := f.ReadAt(data[:], 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	port, err := strconv.ParseUint(strings.TrimSuffix(string(data[:n]), "\n"), 10, 16)
	if err != nil || port == 0 || n == len(data) {
		return 0, lang.Errorf("%s: 콘솔 포트 번호가 올바르지 않습니다", path)
	}
	return uint16(port), nil
}

func publishPort(f *os.File, port uint16) error {
	data := []byte(strconv.Itoa(int(port)) + "\n")
	if _, err := f.WriteAt(data, 1); err != nil {
		return err
	}
	return f.Truncate(int64(1 + len(data)))
}

// watch keeps what the screens show in step with the store. What fails is told and tried again, and the rest goes on.
func (a *consoleAPI) watch(ctx context.Context, seen int64) {
	var stages map[string]string
	// From zero, a notice that came while no console ran is reported when this one starts.
	var notices int64
	for {
		notices = a.reportTasks(notices)
		wait := a.waitChange(ctx)
		if ctx.Err() != nil {
			return
		}
		var stage, follow error
		stages, stage = a.publishStages(stages)
		seen, follow = a.conversations.Follow(seen)
		a.followed(errors.Join(wait, stage, follow))
	}
}

// waitChange waits until the store changed. After a failure it waits no longer than until the next try, also for a store
// that cannot tell of its changes.
func (a *consoleAPI) waitChange(ctx context.Context) error {
	if a.watchErr == nil {
		return a.db.WaitChange(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := a.db.WaitChange(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	if err != nil {
		<-ctx.Done()
	}
	return err
}

// followed lets the screens read what is new, and shows them why it may be late once for each reason.
func (a *consoleAPI) followed(err error) {
	a.mu.Lock()
	before := a.watchErr
	a.watchErr = err
	close(a.changed)
	a.changed = make(chan struct{})
	a.mu.Unlock()
	if fmt.Sprint(before) == fmt.Sprint(err) {
		return
	}
	if err != nil {
		a.output.report(lang.Errorf("상태 갱신 실패, 5초마다 다시 시도함"), err)
	}
	a.settingsChanged()
}

// reportTasks wakes each conversation whose commissioned Task finished or stopped and that has not
// answered it yet. A conversation that cannot be woken shows why on the console output.
func (a *consoleAPI) reportTasks(after int64) int64 {
	ids, next, err := a.db.UnansweredTaskNotices(after)
	if err != nil {
		a.output.report(lang.Errorf("Task 결과 보고 확인 실패"), err)
		return after
	}
	for _, id := range ids {
		if err := a.conversations.ReportTask(id); err != nil && a.ctx.Err() == nil {
			a.output.report(lang.Errorf("%s: Task 결과 보고 시작 실패", id), err)
		}
	}
	return next
}

func (a *consoleAPI) nextChange() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.changed
}

// noFrameNavigation lets a frame of a console page load only what that page or the frame itself made,
// as a PDF needs. Drawings are srcdoc frames, which this does not block. A drawing cannot move itself to
// another site to send data or pose as a page, and what it makes keeps its own policy without a network.
func noFrameNavigation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "frame-src blob:")
		next.ServeHTTP(w, r)
	})
}
