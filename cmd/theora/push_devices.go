package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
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
func (p *pushStore) subscribe(origin, endpoint string, before func() error) (consoleRow, int, error) {
	if !pushOriginValid(origin) {
		return nil, http.StatusBadRequest, errors.New("invalid push origin")
	}
	if _, err := pushEndpoint(endpoint); err != nil {
		return nil, http.StatusBadRequest, err
	}
	if err := before(); err != nil {
		return pushError(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c, _, err := p.config()
	if err != nil {
		return pushError(err)
	}
	d, err := p.data()
	if err != nil {
		return pushError(err)
	}
	id := pushID(origin, endpoint)
	if i, ok := pushFind(c, id); ok {
		return consoleRow{"device": id, "after": c.Devices[i].Start}, http.StatusOK, nil
	}
	c.Devices = append(c.Devices, pushDevice{ID: id, Origin: origin, Endpoint: endpoint, Start: d.Seq})
	if err = p.saveConfig(c); err != nil {
		return pushError(err)
	}
	return consoleRow{"device": id, "after": d.Seq}, http.StatusOK, nil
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

func pushForDevice(n pushNotice, device string) bool {
	return n.Target == "" || n.Target == device
}

func (p *pushStore) notices(origin, device string, after int64) (consoleRow, int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, _, err := p.config()
	if err != nil {
		return pushError(err)
	}
	d, err := p.data()
	if err != nil {
		return pushError(err)
	}
	i, ok := pushFind(c, device)
	if !ok || c.Devices[i].Origin != origin {
		return pushMissing()
	}
	if after < 0 || after > d.Seq {
		return nil, http.StatusBadRequest, errors.New("invalid notice position")
	}
	start := c.Devices[i].Start
	if after > start {
		start = after
	}
	rows := make([]consoleRow, 0)
	for _, n := range d.Journal {
		if n.Seq > start && pushForDevice(n, device) {
			rows = append(rows, consoleRow{"seq": n.Seq, "key": n.Key, "project": n.Project, "title": n.Title, "body": n.Body, "url": n.URL})
		}
	}
	return consoleRow{"notices": rows, "through": d.Seq}, http.StatusOK, nil
}
func (p *pushStore) test(ctx context.Context, origin, device string) (consoleRow, int, error) {
	p.mu.Lock()
	c, key, err := p.config()
	if err != nil {
		p.mu.Unlock()
		return pushError(err)
	}
	d, err := p.data()
	if err != nil {
		p.mu.Unlock()
		return pushError(err)
	}
	i, ok := pushFind(c, device)
	if !ok || c.Devices[i].Origin != origin {
		p.mu.Unlock()
		return pushMissing()
	}
	if d.Seq == int64(^uint64(0)>>1) {
		p.mu.Unlock()
		return pushError(errors.New("push sequence exhausted"))
	}
	d.Seq++
	n := pushNotice{Seq: d.Seq, Key: fmt.Sprintf("test:%d", d.Seq), Title: "Theora", Body: lang.Text(lang.Current(), "테스트 알림입니다"), URL: "/design", Target: device}
	d.Journal = append(d.Journal, n)
	d.Keys[n.Key] = true
	if err = p.saveData(d); err != nil {
		p.mu.Unlock()
		return pushError(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	flight := &pushFlight{cancel: cancel, done: make(chan struct{})}
	if p.flights[device] == nil {
		p.flights[device] = map[*pushFlight]bool{}
	}
	p.flights[device][flight] = true
	subscription := c.Devices[i]
	transport := p.transport
	p.mu.Unlock()
	result, sendErr := sendPush(ctx, transport, key, subscription.Endpoint, origin, time.Now())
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
	if err = p.sent(subscription, n.Seq); err != nil {
		return pushError(err)
	}
	return consoleRow{"ok": true}, http.StatusOK, nil
}

func (p *pushStore) sent(subscription pushDevice, seq int64) error {
	c, _, err := p.config()
	if err != nil {
		return err
	}
	i, ok := pushFind(c, subscription.ID)
	if !ok || c.Devices[i] != subscription {
		return nil
	}
	d, err := p.data()
	if err != nil {
		return err
	}
	if d.Positions[subscription.ID] >= seq {
		return nil
	}
	d.Positions[subscription.ID] = seq
	return p.saveData(d)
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
