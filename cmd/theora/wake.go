package main

import (
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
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
	clients  map[net.Conn]chan struct{}
	done     chan struct{}
}

func openWakePort(address string) (*wakePort, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		_, port, _ := net.SplitHostPort(address)
		return nil, fmt.Errorf(lang.Text(lang.Current(), "%s 포트를 쓰는 프로세스를 종료하라: %w"), port, err)
	}
	return &wakePort{listener: listener, clients: make(map[net.Conn]chan struct{}), done: make(chan struct{})}, nil
}

func (p *wakePort) serve(wake func()) {
	defer close(p.done)
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			return
		}
		done := make(chan struct{})
		p.mu.Lock()
		p.clients[conn] = done
		p.mu.Unlock()
		go p.read(conn, done)
		wake()
	}
}

func (p *wakePort) read(conn net.Conn, done chan struct{}) {
	defer close(done)
	defer func() {
		_ = conn.Close()
		p.mu.Lock()
		delete(p.clients, conn)
		p.mu.Unlock()
	}()
	var data [1]byte
	for {
		if _, err := conn.Read(data[:]); err != nil {
			return
		}
	}
}

func (p *wakePort) close() {
	_ = p.listener.Close()
	<-p.done
	p.mu.Lock()
	var readers []chan struct{}
	for conn, done := range p.clients {
		_ = conn.Close()
		readers = append(readers, done)
	}
	p.mu.Unlock()
	for _, done := range readers {
		<-done
	}
}
