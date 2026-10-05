package maestro

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"io"
	"os"
	"sync"
	"time"
)

type supervisorState string

const (
	stateIdle      supervisorState = "idle"
	stateStarting  supervisorState = "starting"
	stateHealthy   supervisorState = "healthy"
	stateBackoff   supervisorState = "backoff"
	stateExhausted supervisorState = "exhausted"
	stateStopping  supervisorState = "stopping"
	stateStopped   supervisorState = "stopped"
)

type childRecord struct {
	restartReady         chan struct{}
	command              *nativeprocess.Cmd
	process              *os.Process
	pid                  int
	spawnID              string
	generation           uint64
	stdin                io.WriteCloser
	stdout               *os.File
	stderr               *os.File
	clock                monotonicClock
	cancellation         *generationCancellation
	started              time.Time
	heartbeatMu          sync.Mutex
	healthySince         time.Time
	lastHeartbeat        time.Time
	failureAt            time.Time
	healthUpdated        chan struct{}
	healthMonitoring     bool
	startupTimeout       time.Duration
	heartbeatTimeout     time.Duration
	healthFailure        error
	configurationFailure bool
}

func newSpawnID() (string, error) {
	bytes := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, bytes); err != nil {
		return "", fmt.Errorf("generate bridge spawn identity: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}

func startChild(config Config, generation uint64, spawnID string) (*childRecord, error) {
	command := nativeprocess.Command(config.BridgeBin,
		"--data-dir", config.DataDir,
		"--spawn-id", spawnID,
	)
	command.SysProcAttr = bridgeProcessAttributes
	if err := configureAPIChild(command, config.API); err != nil {
		return nil, err
	}
	childInput, parentInput, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create bridge stdin: %w", err)
	}
	parentOutput, childOutput, err := os.Pipe()
	if err != nil {
		closeFiles(parentInput, childInput)
		return nil, fmt.Errorf("create bridge stdout: %w", err)
	}
	parentLog, childLog, err := os.Pipe()
	if err != nil {
		closeFiles(parentInput, childInput, parentOutput, childOutput)
		return nil, fmt.Errorf("create bridge stderr: %w", err)
	}
	command.Stdin = childInput
	command.Stdout = childOutput
	command.Stderr = childLog
	if err := command.Start(); err != nil {
		closeFiles(parentInput, childInput, parentOutput, childOutput, parentLog, childLog)
		return nil, fmt.Errorf("start bridge process: %w", err)
	}
	closeFiles(childInput, childOutput, childLog)
	return &childRecord{
		command:       command,
		process:       command.Process,
		pid:           command.Process.Pid,
		spawnID:       spawnID,
		generation:    generation,
		stdin:         parentInput,
		stdout:        parentOutput,
		stderr:        parentLog,
		clock:         realClock{},
		started:       time.Now(),
		healthUpdated: make(chan struct{}, 1),
		restartReady:  make(chan struct{}, 1),
	}, nil
}

func (child *childRecord) now() time.Time {
	if child.clock == nil {
		return time.Now()
	}
	return child.clock.Now()
}

func closeChildPipes(child *childRecord) {
	_ = child.stdin.Close()
	closeFiles(child.stdout, child.stderr)
}

func closeFiles(files ...*os.File) {
	for _, file := range files {
		_ = file.Close()
	}
}
