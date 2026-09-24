package bridge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestSupervisedAPIListenerFailureStopsRuntime(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 1
	api := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy", LocalAuthBypass: true}
	input, control := io.Pipe()
	defer control.Close()
	output := newLockedBuffer()
	opened := make(chan *bridgeRuntime, 1)
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	open := func(ctx context.Context, c Config) (*bridgeRuntime, error) {
		rt, err := openAPIRuntime(ctx, c, api, newTestLogger(io.Discard), nil)
		if err == nil {
			opened <- rt
		}
		return rt, err
	}
	go func() {
		result <- runLifecycle(ctx, config, newTestLogger(io.Discard), input, output, 5*time.Millisecond, open)
	}()
	decoder := bridgewire.NewEventDecoder(output)
	decodeEvent(t, decoder, time.Second)
	rt := <-opened
	if rt.api.runtime != rt || rt.api.closeRuntime != nil {
		t.Fatal("API acquired a second runtime owner")
	}
	decodeEvent(t, decoder, time.Second)
	wanted := errors.New("listener failure")
	rt.api.failed <- wanted
	select {
	case err := <-result:
		if !errors.Is(err, wanted) {
			t.Fatal("listener failure was hidden", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("health remained alive after API failure")
	}
	assertLeaseReleased(t, config)
}

func TestSupervisedAPIPreReadyFailureReleasesRuntime(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	number, _ := strconv.Atoi(port)
	for _, mode := range []string{"port_in_use", "private_delivery"} {
		t.Run(mode, func(t *testing.T) {
			config := resolvedTestConfig(t, t.TempDir())
			config.ExecutionCapacity = 1
			api := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy"}
			var private io.Writer = failingSessionWriter{}
			if mode == "port_in_use" {
				api.LocalAuthBypass, api.ListenPort, private = true, number, nil
			}
			input, control := io.Pipe()
			defer control.Close()
			var output bytes.Buffer
			err := RunWithAPI(context.Background(), config, api, newTestLogger(io.Discard), input, &output, private)
			if err == nil {
				t.Fatal("startup failure accepted")
			}
			for _, event := range decodeAllEvents(t, output.Bytes()) {
				if event.Type == bridgewire.EventReady {
					t.Fatal("failed API announced ready")
				}
			}
			assertLeaseReleased(t, config)
		})
	}
}

func TestSupervisedAPIClassifiesTrustedAPIIdentityFailure(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 1
	api := LocalAPIConfig{
		Project: "project", AuthorityRevision: "policy", LocalAuthBypass: true,
	}
	input, control := io.Pipe()
	defer control.Close()
	err := RunWithAPI(context.Background(), config, api, newTestLogger(io.Discard), input, io.Discard, nil)
	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatalf("RunWithAPI() error = %v, want invalid configuration classification", err)
	}
	assertLeaseReleased(t, config)
}

func TestSupervisedAPIInitializesFreshCrewFromSeparateRoleRepository(t *testing.T) {
	_, candidate, _ := preparationFixture(t)
	roleRepository, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 1
	api := LocalAPIConfig{
		Project: "project", Principal: "operator", AuthorityRevision: "policy", LocalAuthBypass: true,
		Development: &ProjectDevelopmentConfig{
			GitRepository: candidate.Workspace.GitRepository, RoleContractRepository: roleRepository, WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(),
			IntegrationGitTarget: candidate.IntegrationGitTarget, GoExecutable: filepath.Clean(goPath),
		},
	}
	server, _, err := StartLocalAPI(t.Context(), config, api)
	if err != nil {
		t.Fatal(err)
	}
	current, err := server.runtime.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil || current.Revision != 1 || !reflect.DeepEqual(current.Registry, crew.DefaultRegistry()) || len(current.Contracts) != len(current.Registry.Roles) || len(current.Routes) != 0 {
		t.Fatalf("unexpected fresh Crew configuration: %+v, error=%v", current, err)
	}
	if err = server.Close(); err != nil {
		t.Fatal(err)
	}
	api.Development.RoleContractRepository = filepath.Join(t.TempDir(), "unavailable")
	reopened, _, err := StartLocalAPI(t.Context(), config, api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	after, err := reopened.runtime.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil || after.Revision != current.Revision || after.Digest != current.Digest {
		t.Fatalf("existing Crew was not reused without Role files: before=%+v after=%+v error=%v", current, after, err)
	}
}

func TestSupervisedAPIRejectsInvalidFreshRoleContractRepository(t *testing.T) {
	_, candidate, _ := preparationFixture(t)
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	for name, repository := range map[string]string{
		"empty":    "",
		"relative": "roles",
		"missing":  filepath.Join(t.TempDir(), "missing"),
	} {
		t.Run(name, func(t *testing.T) {
			config := resolvedTestConfig(t, t.TempDir())
			config.ExecutionCapacity = 1
			api := LocalAPIConfig{
				Project: "project", Principal: "operator", AuthorityRevision: "policy", LocalAuthBypass: true,
				Development: &ProjectDevelopmentConfig{
					GitRepository: candidate.Workspace.GitRepository, RoleContractRepository: repository, WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(),
					IntegrationGitTarget: candidate.IntegrationGitTarget, GoExecutable: filepath.Clean(goPath),
				},
			}
			input, control := io.Pipe()
			defer control.Close()
			err = RunWithAPI(context.Background(), config, api, newTestLogger(io.Discard), input, io.Discard, nil)
			if !errors.Is(err, ErrInvalidConfiguration) {
				t.Fatalf("RunWithAPI() error = %v, want invalid Role contract repository classification", err)
			}
			assertLeaseReleased(t, config)
		})
	}
}

type failingSessionWriter struct{}

func (failingSessionWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
