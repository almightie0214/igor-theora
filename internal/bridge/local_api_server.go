package bridge

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const localAPIWriteTimeout = 30 * time.Second

// LocalAPIServer owns the loopback listener and optionally its Bridge runtime. It
// dispatches only with explicit project/development configuration. Embedders
// deliver its session bearer to the operator
// through a trusted local channel; no unauthenticated bootstrap route exists.
type LocalAPIServer struct {
	Origin       string
	server       *http.Server
	handler      *LocalAPI
	runtime      *bridgeRuntime
	served       chan error
	done         chan struct{}
	watched      chan struct{}
	once         sync.Once
	err          error
	development  *developmentSession
	closeRuntime func() error
	failed       chan error
	maestro      *LocalAPI
}

// StartLocalAPI binds an OS-selected port on IPv4 loopback only. External listen
// interfaces are deliberately unsupported, rather than implicitly enabling a
// remote control plane. Returned bearer is ephemeral and never persisted/logged.
func StartLocalAPI(ctx context.Context, runtimeConfig Config, apiConfig LocalAPIConfig) (*LocalAPIServer, string, error) {
	if apiConfig.Development != nil {
		capacity := runtimeConfig.ExecutionCapacity
		if capacity == 0 {
			capacity = 1
		}
		return StartDevelopmentSession(ctx, runtimeConfig, DevelopmentSessionConfig{API: apiConfig, Capacity: capacity})
	}
	return startLocalAPI(ctx, runtimeConfig, apiConfig, nil)
}

func startLocalAPI(ctx context.Context, runtimeConfig Config, apiConfig LocalAPIConfig, development *DevelopmentSessionConfig) (*LocalAPIServer, string, error) {
	if apiConfig.ListenPort < 0 || apiConfig.ListenPort > 65535 {
		return nil, "", errors.New("invalid loopback port")
	}
	rt, err := openRuntime(ctx, runtimeConfig)
	if err != nil {
		return nil, "", err
	}
	s, token, err := serveLocalAPI(ctx, rt, apiConfig, development, rt.Close)
	if err != nil {
		return nil, "", errors.Join(err, rt.Close())
	}
	return s, token, nil
}

// serveLocalAPI borrows already-open owners. The caller chooses who closes the
// runtime before any goroutine starts; the supervised lifecycle retains ownership.
func serveLocalAPI(ctx context.Context, rt *bridgeRuntime, apiConfig LocalAPIConfig, development *DevelopmentSessionConfig, closeRuntime func() error) (*LocalAPIServer, string, error) {
	if apiConfig.ListenPort < 0 || apiConfig.ListenPort > 65535 {
		return nil, "", errors.New("invalid loopback port")
	}
	if development != nil {
		if err := configureDevelopmentRuntime(ctx, rt, *development); err != nil {
			return nil, "", err
		}
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(apiConfig.ListenPort)))
	if err != nil {
		return nil, "", err
	}
	origin := "http://" + listener.Addr().String()
	handler, token, err := rt.newLocalAPI(apiConfig, origin)
	if err != nil {
		_ = listener.Close()
		return nil, "", err
	}
	bindTemporaryToolPort(rt, apiConfig)
	s := &LocalAPIServer{Origin: origin, handler: handler, runtime: rt, served: make(chan error, 1), done: make(chan struct{}), watched: make(chan struct{}), closeRuntime: closeRuntime, failed: make(chan error, 1)}
	if err := s.connectMaestro(apiConfig); err != nil {
		listener.Close()
		handler.Close()
		return nil, "", err
	}
	if development != nil {
		execution, cancel := context.WithCancel(ctx)
		s.development = &developmentSession{rt: rt, config: *development, gates: make(map[string]*sessionGate), done: make(chan struct{}), cancel: cancel}
		handler.changed = s.development.signal.wake
		handler.developmentRoutes(s.development)
		go s.development.run(execution)
	}
	s.server = &http.Server{Handler: http.HandlerFunc(s.serveHTTP), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: localAPIWriteTimeout, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		err := s.server.Serve(listener)
		s.served <- err
		if !errors.Is(err, http.ErrServerClosed) {
			s.failed <- err
		}
	}()
	go func() {
		defer close(s.watched)
		select {
		case <-ctx.Done():
			s.shutdown()
		case <-s.done:
		}
	}()
	return s, token, nil
}

// Close joins requests and the listener before closing owner stores/data lease.
// It also joins the context watcher and is safe to call after cancellation.
func (s *LocalAPIServer) Close() error {
	s.shutdown()
	<-s.watched
	return s.err
}

func (s *LocalAPIServer) shutdown() {
	s.once.Do(func() {
		if s.development != nil {
			s.development.cancel()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr := s.server.Shutdown(ctx)
		if shutdownErr != nil {
			_ = s.server.Close()
		}
		serveErr := <-s.served
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		s.handler.Close()
		if s.maestro != nil {
			s.maestro.Close()
		}
		if s.development != nil {
			<-s.development.done
		}
		var runtimeErr error
		if s.closeRuntime != nil {
			runtimeErr = s.closeRuntime()
		}
		s.err = errors.Join(shutdownErr, serveErr, runtimeErr)
		close(s.done)
	})
}
