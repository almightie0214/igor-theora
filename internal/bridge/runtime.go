package bridge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"

	_ "modernc.org/sqlite"
)

const databaseProbeTimeout = 5 * time.Second
const flowClaimLeaseDuration = 30 * time.Second

var errDataDirectoryInUse = errors.New("bridge data directory is already in use")

// bridgeRuntime owns resources that live for one Bridge process invocation.
type bridgeRuntime struct {
	agents              *agentRuntime
	root                Root
	database            *sql.DB
	lease               *runtimeLease
	api                 *LocalAPIServer
	executionStartLocks [32]sync.Mutex

	closeOnce sync.Once
	closeErr  error
}

// openRuntime prepares the data directory, takes its exclusive runtime lease,
// probes SQLite, and then constructs the typed subsystem roots.
func openRuntime(ctx context.Context, config Config) (_ *bridgeRuntime, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(config.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory %q: %w", config.DataDir, err)
	}
	canonicalDataDir, err := filepath.EvalSymlinks(config.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve canonical data directory %q: %w", config.DataDir, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	lease, err := acquireRuntimeLease(canonicalDataDir, config.SpawnID)
	if err != nil {
		return nil, err
	}
	runtime := &bridgeRuntime{lease: lease}
	defer func() {
		if err != nil {
			err = errors.Join(err, runtime.Close())
		}
	}()

	if err = ctx.Err(); err != nil {
		return nil, err
	}
	runtime.database, err = openDatabase(ctx, filepath.Join(canonicalDataDir, "bridge.sqlite3"))
	if err != nil {
		return nil, err
	}
	if err = prepareOwnerStorage(ctx, runtime.database); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	runtime.root = Root{flow: flow.New(), crew: crew.New()}
	runtime.root.flow, err = flow.Open(ctx, runtime.database)
	if err != nil {
		return nil, fmt.Errorf("open Flow: %w", err)
	}
	if err = runtime.root.flow.Initialize(ctx, flow.RuntimePolicy{LeaseDuration: flowClaimLeaseDuration}); err != nil {
		return nil, fmt.Errorf("initialize Flow: %w", err)
	}
	runtime.root.crew, err = crew.Open(ctx, runtime.database)
	if err != nil {
		return nil, fmt.Errorf("open Crew: %w", err)
	}
	runtime.root.studio, err = studio.OpenStore(ctx, runtime.database)
	if err != nil {
		return nil, fmt.Errorf("open Studio: %w", err)
	}
	runtime.agents = newAgentRuntime(runtime.root)
	return runtime, nil
}

// prepareOwnerStorage runs under the data-directory lease and before either
// owner opens. The one transaction prevents a half-initialized current pair.
func prepareOwnerStorage(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err = flow.InitializeFeatureStorage(ctx, tx); err != nil {
		return err
	}
	if err = studio.InitializeFeatureStorage(ctx, tx); err != nil {
		return err
	}
	flowState, err := flow.InspectStorage(ctx, tx)
	if err != nil {
		return err
	}
	studioState, err := studio.InspectStorage(ctx, tx)
	if err != nil {
		return err
	}
	switch {
	case flowState == flow.StorageEmpty && studioState == studio.StorageEmpty:
		if err = flow.InitializeStorage(ctx, tx); err == nil {
			err = studio.InitializeStorage(ctx, tx)
		}
		if err != nil {
			return err
		}
		return tx.Commit()
	case flowState == flow.StorageCurrent && studioState == studio.StorageCurrent:
		return tx.Commit()
	default:
		return fmt.Errorf("Flow/Studio storage contract mismatch: flow=%d studio=%d", flowState, studioState)
	}
}

func sqliteDSN(databasePath string) string {
	path := filepath.ToSlash(databasePath)
	volume := filepath.VolumeName(databasePath)
	if len(volume) == 2 && volume[1] == ':' {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func openDatabase(ctx context.Context, databasePath string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", sqliteDSN(databasePath))
	if err != nil {
		return nil, fmt.Errorf("open SQLite database %q: %w", databasePath, err)
	}
	database.SetMaxOpenConns(1)
	probeContext, cancel := context.WithTimeout(ctx, databaseProbeTimeout)
	defer cancel()
	if err := database.PingContext(probeContext); err != nil {
		return nil, errors.Join(
			fmt.Errorf("ping SQLite database %q: %w", databasePath, err),
			database.Close(),
		)
	}
	var userVersion int
	if err := database.QueryRowContext(probeContext, "PRAGMA user_version").Scan(&userVersion); err != nil {
		return nil, errors.Join(
			fmt.Errorf("probe SQLite database %q: %w", databasePath, err),
			database.Close(),
		)
	}
	return database, nil
}

// Close releases initialized resources in reverse order. It is idempotent.
func (runtime *bridgeRuntime) Close() error {
	runtime.closeOnce.Do(func() {
		if runtime.api != nil {
			runtime.closeErr = errors.Join(runtime.closeErr, runtime.api.Close())
		}
		if runtime.agents != nil {
			runtime.agents.Stop()
		}
		if runtime.root.studio != nil {
			runtime.root.studio.Shutdown()
		}
		runtime.root.crew.Shutdown()
		runtime.root.flow.Shutdown()
		if runtime.database != nil {
			runtime.closeErr = errors.Join(runtime.closeErr, runtime.database.Close())
		}
		if runtime.lease != nil {
			runtime.closeErr = errors.Join(runtime.closeErr, runtime.lease.Close())
		}
	})
	return runtime.closeErr
}
