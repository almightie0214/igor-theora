//go:build theora_fixture && windows

package bridge

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/maestro"
	"github.com/almightie0214/igor-theora/internal/maestro/incident"
)

func startProductMaestroPeer(t *testing.T, session []byte, observed ...io.Writer) *incident.ConflictIncidents {
	t.Helper()
	incidents, stop := startProductMaestroPeerAt(t, session, t.TempDir(), observed...)
	t.Cleanup(stop)
	return incidents
}

func startProductMaestroPeerAt(t *testing.T, session []byte, directory string, observed ...io.Writer) (*incident.ConflictIncidents, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	store, err := incident.OpenProcessStore(ctx, directory)
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	logOutput := io.Discard
	if len(observed) != 0 {
		logOutput = observed[0]
	}
	go func() {
		done <- store.Incidents.RunProcessPeer(ctx, reader, slog.New(slog.NewTextHandler(logOutput, nil)), maestro.DefaultPeerRequestTimeout)
	}()
	if _, err = writer.Write(session); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			writer.Close()
			<-done
			store.Close()
		})
	}
	return store.Incidents, stop
}
