package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
)

// Impossible TCP ports make any connection that bypasses dial fail before real I/O.
type memoryNetwork struct {
	mu        sync.Mutex
	next      int
	listeners map[string]*memoryListener
}

func newMemoryNetwork() *memoryNetwork {
	return &memoryNetwork{next: 65536, listeners: make(map[string]*memoryListener)}
}

func (n *memoryNetwork) listen(network, address string) (net.Listener, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	host, port, err := net.SplitHostPort(address)
	if err != nil || network != "tcp" || host != "127.0.0.1" {
		return nil, fmt.Errorf("invalid memory listen address: %s %s", network, address)
	}
	p, err := strconv.Atoi(port)
	if err != nil || p != 0 && p < 65536 {
		return nil, fmt.Errorf("invalid memory port: %s", port)
	}
	if p == 0 {
		p = n.next
		n.next++
	}
	addr := &net.TCPAddr{IP: net.ParseIP(host), Port: p}
	address = addr.String()
	if n.listeners[address] != nil {
		return nil, fmt.Errorf("memory address already listening: %s", address)
	}
	l := &memoryListener{network: n, addr: addr, connections: make(chan net.Conn), closed: make(chan struct{})}
	n.listeners[address] = l
	return l, nil
}

func (n *memoryNetwork) dial(ctx context.Context, network, address string) (net.Conn, error) {
	n.mu.Lock()
	l := n.listeners[address]
	n.mu.Unlock()
	if network != "tcp" || l == nil {
		return nil, fmt.Errorf("unknown memory address: %s %s", network, address)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client, server := net.Pipe()
	select {
	case l.connections <- server:
		return client, nil
	case <-l.closed:
		_ = client.Close()
		_ = server.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = client.Close()
		_ = server.Close()
		return nil, ctx.Err()
	}
}

type memoryListener struct {
	network     *memoryNetwork
	addr        *net.TCPAddr
	connections chan net.Conn
	closed      chan struct{}
}

func (l *memoryListener) Addr() net.Addr { return l.addr }
func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.connections:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *memoryListener) Close() error {
	l.network.mu.Lock()
	defer l.network.mu.Unlock()
	select {
	case <-l.closed:
	default:
		close(l.closed)
		delete(l.network.listeners, l.addr.String())
	}
	return nil
}

type memoryServer struct {
	URL    string
	server *http.Server
	done   chan struct{}
	err    error
}

func (n *memoryNetwork) serve(address string, handler http.Handler) (*memoryServer, error) {
	l, err := n.listen("tcp", address)
	if err != nil {
		return nil, err
	}
	s := &memoryServer{URL: "http://" + l.Addr().String(), server: &http.Server{Handler: handler}, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		s.err = s.server.Serve(l)
		if errors.Is(s.err, http.ErrServerClosed) {
			s.err = nil
		}
	}()
	return s, nil
}

func (s *memoryServer) Close() error {
	err := s.server.Close()
	<-s.done
	return errors.Join(err, s.err)
}

func (n *memoryNetwork) server(t *testing.T, handler http.Handler) *memoryServer {
	t.Helper()
	s, err := n.serve("127.0.0.1:0", handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func (n *memoryNetwork) client(t *testing.T) *http.Client {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DialContext: n.dial}}
	t.Cleanup(client.CloseIdleConnections)
	return client
}
