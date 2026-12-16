package theora

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleAPI struct {
	inApp                  bool
	codes                  loginCodes
	stop                   shutdown
	output                 *consoleOutput
	ctx                    context.Context
	loginMu                sync.Mutex
	login                  *accountLogin
	conversations          *conversation.Engine
	streams                map[chan string]bool
	starting               map[string]bool
	db                     *store.Store
	addr, home, executable string
	profile                string
	mu                     sync.Mutex
	changed                chan struct{}
	waitErr                error
	client                 *http.Client
	judgeProblems          judge.Problems
	providerClient         *http.Client
	retaining              map[string]*itemLock
	archivePolicyMu        sync.Mutex
	retentionErr           error
	rolesMu                sync.Mutex
	wg                     sync.WaitGroup
	catalogMu              sync.Mutex
	catalogJobs            map[string]*catalogJob
	accountsMu             sync.Mutex
	mcpMu                  sync.Mutex
	skillsMu               sync.Mutex
	mcpTests               map[string]mcpTest
	mcpLogging, mcpStates  map[string]*mcpLoginWait
	lastPushFailure        *pushFailure
}

func console(ctx context.Context, home, profile string, args []string, client *http.Client, stderr io.Writer, ready chan<- string) (result error) {
	flags := flag.NewFlagSet("console", flag.ContinueOnError)
	flags.SetOutput(stderr)
	addr := flags.String("addr", "127.0.0.1:7317", "루프백 IP와 포트")
	if err := flags.Parse(args); err != nil {
		return err
	}
	endpoint, err := netip.ParseAddrPort(*addr)
	if err != nil || !endpoint.Addr().IsLoopback() || flags.NArg() != 0 {
		return errors.New("콘솔 주소에는 루프백 IP와 포트를 지정하세요")
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	defer func() {
		if db != nil {
			result = errors.Join(result, db.Close())
		}
	}()
	path := filepath.Join(home, "data", "console.lock")
	listener, release, err := listenConsole(path, endpoint.String())
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	defer listener.Close()
	actual := listener.Addr().String()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	guard := startWatcher(exe)
	output := &consoleOutput{terminal: stderr, executable: exe, clients: make(map[chan DesktopEvent]bool), progress: make(chan string, 32)}

	api, token, closeAPI, err := consoleHandler(ctx, db, home, profile, actual, exe, client, output)
	if err != nil {
		return errors.Join(err, guard.abortStartup())
	}
	api.inApp = ready != nil
	api.stop = newShutdown()
	server := http.Server{Handler: noFrameNavigation(api.authorize(token, api.routes())), ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	var wg sync.WaitGroup
	wg.Go(func() { err = server.Serve(listener); cancel() })
	if ready == nil {
		fmt.Fprintf(stderr, "console: http://%s%s\nTailscale serve 주소 뒤에 %s을 붙여 여세요\n로그인 주소는 한 번만 쓸 수 있으며 이 PC의 셸 권한을 줍니다(패널 터미널)\n", actual, api.codes.issue(), api.codes.issue())
	} else {
		ready <- actual
	}
	output.line("progress", "지난 세션의 샌드박스 정리 중")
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

// consoleHandler binds the API to one home, user profile and listener. Close it before its store.
func consoleHandler(ctx context.Context, db *store.Store, home, profile, addr, executable string, client *http.Client, output *consoleOutput) (*consoleAPI, string, func(), error) {
	token, err := consoleToken(home)
	if err != nil {
		return nil, "", nil, err
	}
	cursor, err := db.PushTip()
	if err != nil {
		return nil, "", nil, err
	}
	pushClient := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if client != nil {
		pushClient.Transport = client.Transport
	}
	api := &consoleAPI{output: output, db: db, home: home, executable: executable, profile: profile, addr: addr, changed: make(chan struct{}), streams: map[chan string]bool{}, client: &pushClient, providerClient: client, starting: make(map[string]bool)}
	ctx, cancel := context.WithCancel(ctx)
	api.ctx = ctx
	if err := api.openConversations(ctx); err != nil {
		cancel()
		return nil, "", nil, err
	}
	api.retaining = make(map[string]*itemLock)
	api.catalogJobs = make(map[string]*catalogJob)
	api.mcpTests, api.mcpLogging, api.mcpStates = map[string]mcpTest{}, map[string]*mcpLoginWait{}, map[string]*mcpLoginWait{}
	api.wg.Go(func() { api.watch(ctx, cursor) })
	return api, token, func() {
		api.catalogMu.Lock()
		cancel()
		api.catalogMu.Unlock()
		api.stopLogin()
		api.conversations.Close()
		api.wg.Wait()
	}, nil
}

// Serialize address publication with competing startups. This byte is beyond the address.
func listenConsole(path, addr string) (net.Listener, func() error, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if err := lockBarrier(f); err != nil {
		return nil, nil, err
	}
	// Closing f releases the publication lock after the address is written.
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
		return nil, nil, existingConsole(path)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		release()
		return nil, nil, err
	}
	if err := publishAddress(f, listener.Addr().String()); err != nil {
		listener.Close()
		release()
		return nil, nil, err
	}
	return listener, release, nil
}

func existingConsole(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Seek(1, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return err
	}
	return existingServer(strings.TrimSpace(string(data)))
}

func publishAddress(f *os.File, addr string) error {
	data := []byte(addr + "\n")
	if _, err := f.WriteAt(data, 1); err != nil {
		return err
	}
	return f.Truncate(int64(1 + len(data)))
}

func (a *consoleAPI) watch(ctx context.Context, cursor store.PushCursor) {
	var sends sync.WaitGroup
	var stages map[string]string
	defer sends.Wait()
	// From zero, a notice that came while no console ran is reported when this one starts.
	var notices int64
	for ctx.Err() == nil {
		notices = a.reportTasks(notices)
		err := a.db.WaitChange(ctx)
		if err == nil {
			stages, err = a.publishStages(stages)
		}
		a.mu.Lock()
		a.waitErr = err
		close(a.changed)
		a.changed = make(chan struct{})
		a.mu.Unlock()
		if err != nil {
			return
		}
		cursor = a.dispatchPush(ctx, cursor, &sends)
	}
}

// reportTasks wakes each conversation whose commissioned Task landed or stopped and that has not
// answered it yet. A conversation that cannot be woken shows why on the console output.
func (a *consoleAPI) reportTasks(after int64) int64 {
	ids, next, err := a.db.UnansweredTaskNotices(after)
	if err != nil {
		a.output.report("Task 결과 보고 확인 실패", err)
		return after
	}
	for _, id := range ids {
		if err := a.conversations.Wake(id); err != nil && a.ctx.Err() == nil {
			a.output.report(id+": Task 결과 보고 시작 실패", err)
		}
	}
	return next
}

func (a *consoleAPI) subscription() (<-chan struct{}, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.changed, a.waitErr
}

// noFrameNavigation lets no frame of a console page load a URL. Drawings are srcdoc frames, which
// this does not block, so a drawing cannot move itself to another site to send data or pose as a page.
func noFrameNavigation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "frame-src 'none'")
		next.ServeHTTP(w, r)
	})
}
