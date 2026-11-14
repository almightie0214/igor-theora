package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func pushFind(c pushConfig, id string) (int, bool) {
	for i, d := range c.Devices {
		if d.ID == id {
			return i, true
		}
	}
	return 0, false
}
func pushError(err error) (consoleRow, int, error) { return nil, http.StatusInternalServerError, err }
func pushMissing() (consoleRow, int, error) {
	return nil, http.StatusNotFound, errors.New("push device not found")
}
func (p *pushStore) status(origin, device string) (consoleRow, int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, key, err := p.config()
	if err != nil {
		return pushError(err)
	}
	if _, err = p.data(); err != nil {
		return pushError(err)
	}
	_, err = os.Stat(filepath.Join(p.home, "config", "push.json"))
	if os.IsNotExist(err) {
		err = p.saveConfig(c)
	}
	if err != nil {
		return pushError(errors.New("push state read or write failed"))
	}
	active := false
	if i, ok := pushFind(c, device); ok && c.Devices[i].Origin == origin {
		active = true
	}
	return consoleRow{"supported": true, "active": active, "public_key": pushPublicKey(key)}, http.StatusOK, nil
}

func (p *pushStore) subscribe(origin, endpoint, p256dh, auth string) (consoleRow, int, error) {
	if !pushOriginValid(origin) {
		return nil, http.StatusBadRequest, errors.New("invalid push origin")
	}
	if _, err := pushEndpoint(endpoint); err != nil {
		return nil, http.StatusBadRequest, err
	}
	if _, _, err := pushKeys(p256dh, auth); err != nil {
		return nil, http.StatusBadRequest, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c, _, err := p.config()
	if err != nil {
		return pushError(err)
	}
	id := pushID(origin, endpoint)
	device := pushDevice{ID: id, Origin: origin, Endpoint: endpoint, P256dh: p256dh, Auth: auth}
	if i, ok := pushFind(c, id); ok {
		c.Devices[i] = device
	} else {
		c.Devices = append(c.Devices, device)
	}
	if err = p.saveConfig(c); err != nil {
		return pushError(err)
	}
	return consoleRow{"device": id}, http.StatusOK, nil
}

func (p *pushStore) unsubscribe(origin, device string) (consoleRow, int, error) {
	p.mu.Lock()
	c, _, err := p.config()
	if err != nil {
		p.mu.Unlock()
		return pushError(err)
	}
	if _, err = p.data(); err != nil {
		p.mu.Unlock()
		return pushError(err)
	}
	i, ok := pushFind(c, device)
	if ok && c.Devices[i].Origin != origin {
		p.mu.Unlock()
		return pushMissing()
	}
	if ok {
		c.Devices = append(c.Devices[:i], c.Devices[i+1:]...)
		if err = p.saveConfig(c); err != nil {
			p.mu.Unlock()
			return pushError(err)
		}
	}
	pending := p.cancelFlights(device)
	p.mu.Unlock()
	for _, flight := range pending {
		<-flight.done
	}
	return consoleRow{"ok": true}, http.StatusOK, nil
}

func (p *pushStore) cancelFlights(device string) []*pushFlight {
	var pending []*pushFlight
	for flight := range p.flights[device] {
		flight.cancel()
		pending = append(pending, flight)
	}
	return pending
}

func (p *pushStore) test(ctx context.Context, origin, device string) (consoleRow, int, error) {
	p.mu.Lock()
	c, key, err := p.config()
	if err != nil {
		p.mu.Unlock()
		return pushError(err)
	}
	i, ok := pushFind(c, device)
	if !ok || c.Devices[i].Origin != origin {
		p.mu.Unlock()
		return pushMissing()
	}
	ctx, cancel := context.WithCancel(ctx)
	flight := &pushFlight{ctx: ctx, cancel: cancel, done: make(chan struct{}), active: &pushMessage{}}
	if p.flights[device] == nil {
		p.flights[device] = map[*pushFlight]bool{}
	}
	p.flights[device][flight] = true
	subscription := c.Devices[i]
	transport := p.transport
	p.mu.Unlock()
	result, sendErr := sendPush(ctx, transport, key, subscription.Endpoint, origin, time.Now(), nil)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	defer close(flight.done)
	delete(p.flights[device], flight)
	if result == pushExpired && ctx.Err() == nil {
		if err = p.expire(subscription); err != nil {
			return pushError(err)
		}
	}
	if sendErr != nil {
		return nil, http.StatusBadGateway, errors.New("push delivery failed")
	}
	if result != pushAccepted {
		return nil, http.StatusGone, errors.New("push subscription expired")
	}
	if ctx.Err() != nil {
		return nil, http.StatusBadGateway, errors.New("push delivery canceled")
	}
	return consoleRow{"ok": true}, http.StatusOK, nil
}

func (p *pushStore) expire(subscription pushDevice) error {
	c, _, err := p.config()
	if err != nil {
		return err
	}
	i, ok := pushFind(c, subscription.ID)
	if !ok || c.Devices[i] != subscription {
		return nil
	}
	c.Devices = append(c.Devices[:i], c.Devices[i+1:]...)
	if err := p.saveConfig(c); err != nil {
		return err
	}
	p.cancelFlights(subscription.ID)
	return nil
}
