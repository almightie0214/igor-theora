package main

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// sendPending fixes the journal boundary before starting independent deliveries.
func (p *pushStore) sendPending(ctx context.Context, wg *sync.WaitGroup, wake func()) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c, key, err := p.config()
	if err != nil {
		return err
	}
	d, err := p.data()
	if err != nil {
		return err
	}
	var failures error
	for _, device := range c.Devices {
		if len(p.flights[device.ID]) != 0 {
			continue
		}
		after := d.Positions[device.ID]
		if device.Start > after {
			after = device.Start
		}
		if after >= d.Seq {
			continue
		}
		targeted := false
		for _, n := range d.Journal {
			if n.Seq > after && pushForDevice(n, device.ID) {
				targeted = true
				break
			}
		}
		if !targeted {
			if err := p.sent(device, d.Seq); err != nil {
				failures = errors.Join(failures, err)
			}
			continue
		}
		flightCtx, cancel := context.WithCancel(ctx)
		flight := &pushFlight{cancel: cancel, done: make(chan struct{})}
		if p.flights[device.ID] == nil {
			p.flights[device.ID] = map[*pushFlight]bool{}
		}
		p.flights[device.ID][flight] = true
		wg.Add(1)
		go p.sendDevice(flightCtx, wg, flight, device, key, d.Seq, wake)
	}
	return failures
}

func (p *pushStore) sendDevice(ctx context.Context, wg *sync.WaitGroup, flight *pushFlight, device pushDevice, key *ecdsa.PrivateKey, through int64, wake func()) {
	defer wg.Done()
	defer flight.cancel()
	result, err := sendPush(ctx, p.transport, key, device.Endpoint, device.Origin, time.Now())
	p.mu.Lock()
	defer p.mu.Unlock()
	defer close(flight.done)
	delete(p.flights[device.ID], flight)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		switch result {
		case pushAccepted:
			err = p.sent(device, through)
			if err == nil && wake != nil {
				var current pushData
				current, err = p.data()
				if err == nil && current.Seq > through {
					wake()
				}
			}
		case pushExpired:
			err = p.expire(device)
		}
	}
	if err != nil {
		slog.Warn("push delivery failed", "error", err)
	}
}
