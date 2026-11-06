package main

import (
	"context"
	"crypto/ecdsa"
	"log/slog"
	"sync"
	"time"
)

// sendPending starts one bodyless delivery per device when a new notice key asked for it; a device already delivering skips, since the same empty push is on its way.
func (p *pushStore) sendPending(ctx context.Context, wg *sync.WaitGroup, pending bool) error {
	if !pending {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c, key, err := p.config()
	if err != nil {
		return err
	}
	for _, device := range c.Devices {
		if len(p.flights[device.ID]) != 0 {
			continue
		}
		flightCtx, cancel := context.WithCancel(ctx)
		flight := &pushFlight{cancel: cancel, done: make(chan struct{})}
		if p.flights[device.ID] == nil {
			p.flights[device.ID] = map[*pushFlight]bool{}
		}
		p.flights[device.ID][flight] = true
		wg.Add(1)
		go p.sendDevice(flightCtx, wg, flight, device, key)
	}
	return nil
}

func (p *pushStore) sendDevice(ctx context.Context, wg *sync.WaitGroup, flight *pushFlight, device pushDevice, key *ecdsa.PrivateKey) {
	defer wg.Done()
	defer flight.cancel()
	result, err := sendPush(ctx, p.transport, key, device.Endpoint, device.Origin, time.Now(), nil)
	p.mu.Lock()
	defer p.mu.Unlock()
	defer close(flight.done)
	delete(p.flights[device.ID], flight)
	if ctx.Err() != nil {
		return
	}
	if err == nil && result == pushExpired {
		err = p.expire(device)
	}
	if err != nil {
		slog.Warn("push delivery failed", "error", err)
	}
}
