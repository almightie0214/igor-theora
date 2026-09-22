package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/maestro"
	"github.com/almightie0214/igor-theora/internal/maestro/incident"
)

func startIncidentPeer(ctx context.Context, c *maestro.Config, logger *slog.Logger) (func(), error) {
	if c.API == nil {
		return func() {}, nil
	}
	store, err := incident.OpenProcessStore(ctx, filepath.Join(c.DataDir, "maestro"))
	if err != nil {
		return nil, err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, store.Close())
	}
	c.API.PeerSession = writer
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := store.Incidents.RunProcessPeer(ctx, reader, logger, c.PeerRequestTimeout); err != nil && ctx.Err() == nil {
			logger.Error("Maestro conflict peer stopped", "event", "maestro_peer_failed", "error", err.Error())
		}
	}()
	return func() { cancel(); reader.Close(); writer.Close(); <-done; store.Close() }, nil
}
