package main

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

func (p *pushStore) sendPending(ctx context.Context, wg *sync.WaitGroup) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.outbox) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c, key, err := p.config()
	if err != nil {
		return err
	}
	for _, device := range c.Devices {
		p.queueDevice(ctx, wg, device, key)
	}
	p.outbox = nil
	return nil
}

// The store lock covers admission, replacement and sender registration together.
func (p *pushStore) queueDevice(ctx context.Context, wg *sync.WaitGroup, device pushDevice, key *ecdsa.PrivateKey) {
	var sender *pushFlight
	generalActive := false
	for flight := range p.flights[device.ID] {
		if flight.ctx.Err() != nil {
			continue
		}
		if flight.queue != nil {
			sender = flight
		}
		generalActive = generalActive || (flight.active != nil && flight.active.Tag == "")
	}
	var queue []pushMessage
	if sender != nil {
		queue = sender.queue
	}
	for _, message := range p.outbox {
		if message.Tag != "" || !generalActive {
			pushEnqueue(&queue, message)
		}
	}
	if sender != nil {
		sender.queue = queue
	} else if len(queue) != 0 {
		flightCtx, cancel := context.WithCancel(ctx)
		flight := &pushFlight{ctx: flightCtx, cancel: cancel, done: make(chan struct{}), queue: queue}
		if p.flights[device.ID] == nil {
			p.flights[device.ID] = map[*pushFlight]bool{}
		}
		p.flights[device.ID][flight] = true
		wg.Add(1)
		go p.sendDevice(wg, flight, device, key)
	}
}

func (p *pushStore) sendDevice(wg *sync.WaitGroup, flight *pushFlight, device pushDevice, key *ecdsa.PrivateKey) {
	defer wg.Done()
	defer flight.cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	defer close(flight.done)
	defer delete(p.flights[device.ID], flight)
	for flight.ctx.Err() == nil && len(flight.queue) != 0 {
		message := flight.queue[0]
		flight.queue = flight.queue[1:]
		flight.active = &message
		p.mu.Unlock()
		payload, err := message.encrypt(device)
		result := pushFailed
		if err == nil {
			result, err = sendPush(flight.ctx, p.transport, key, device.Endpoint, device.Origin, time.Now(), payload)
		}
		p.mu.Lock()
		flight.active = nil
		if flight.ctx.Err() != nil {
			return
		}
		if err == nil && result == pushExpired {
			if err := p.expire(device); err != nil {
				slog.Warn("push expiration failed", "error", err)
			}
			return
		}
		if err != nil {
			slog.Warn("push delivery failed", "error", err)
		}
	}
}

func (m pushMessage) encrypt(device pushDevice) (*pushPayload, error) {
	if m.Tag == "" {
		return nil, nil
	}
	plaintext, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	public, auth, err := pushKeys(device.P256dh, device.Auth)
	if err != nil {
		return nil, err
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	body, err := encryptPush(plaintext, public.Bytes(), auth, ephemeral, salt)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(m.Tag))
	return &pushPayload{Body: body, Topic: base64.RawURLEncoding.EncodeToString(sum[:24])}, nil
}
