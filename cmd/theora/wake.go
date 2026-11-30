package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strings"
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

type wakePort struct {
	listener net.Listener
	mu       sync.Mutex
	clients  map[net.Conn]chan struct{}
	done     chan struct{}
	judge    func() judgeReading
	demand   func(project string) // "!<project path>\n": the sender asks for that project to be prepared.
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
		wake()
		go p.read(conn, done)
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
	reader := bufio.NewReader(conn)
	b, err := reader.ReadByte()
	if err != nil {
		return
	}
	if b == '?' {
		p.readJudge(conn, reader)
		return
	}
	if b == '!' {
		line, err := reader.ReadString('\n')
		if err == nil && p.demand != nil {
			p.demand(strings.TrimSuffix(line, "\n"))
		}
	}
	for {
		if _, err := reader.ReadByte(); err != nil {
			return
		}
	}
}

func (p *wakePort) readJudge(conn net.Conn, reader *bufio.Reader) {
	if err := conn.SetDeadline(time.Now().Add(wakeTimeout)); err != nil {
		return
	}
	line, err := reader.ReadSlice('\n')
	result := judgeReading{Error: "invalid judge query"}
	if err == nil && string(line) == "judge\n" && p.judge != nil {
		result = p.judge()
	}
	if err := json.NewEncoder(conn).Encode(result); err != nil {
		return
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
