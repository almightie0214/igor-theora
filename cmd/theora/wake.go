package main

import (
	"fmt"
	"net"
	"sync"
	"time"
)

const wakeAddress = "127.0.0.1:7471"
const wakeTimeout = time.Second

func wakeTarget(addresses []string) string {
	if len(addresses) > 0 && addresses[0] != "" {
		return addresses[0]
	}
	return wakeAddress
}

func connectWake(address string) {
	conn, err := net.DialTimeout("tcp", wakeTarget([]string{address}), time.Second)
	if err == nil {
		_ = conn.Close()
	}
}

type wakePort struct {
	listener net.Listener
	mu       sync.Mutex
	clients  map[net.Conn]bool
	done     chan struct{}
}

func openWakePort(address string) (*wakePort, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		_, port, _ := net.SplitHostPort(address)
		return nil, fmt.Errorf("%s 포트를 쓰는 프로세스를 종료하라: %w", port, err)
	}
	return &wakePort{listener: listener, clients: make(map[net.Conn]bool), done: make(chan struct{})}, nil
}

func (p *wakePort) serve(wake func()) {
	defer close(p.done)
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		p.clients[conn] = true
		p.mu.Unlock()
		wake()
	}
}

func (p *wakePort) tick() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for conn := range p.clients {
		_ = conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		if _, err := conn.Write([]byte{'\n'}); err != nil {
			_ = conn.Close()
			delete(p.clients, conn)
		}
	}
}

func (p *wakePort) close() {
	_ = p.listener.Close()
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	for conn := range p.clients {
		_ = conn.Close()
	}
}
