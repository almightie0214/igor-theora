package main

import (
	"sync"

	"github.com/almightie0214/igor-theora/core/engine"
)

type hostSlots struct {
	mu    sync.Mutex
	limit int
	used  map[string]int
	wake  func()
}

type hostProjectSlots struct {
	host *hostSlots
	key  string
}

func (s *hostSlots) project(key string) engine.Slots {
	return hostProjectSlots{host: s, key: key}
}

func (s *hostSlots) setLimit(limit int) {
	s.mu.Lock()
	s.limit = limit
	s.mu.Unlock()
}

func (s *hostSlots) total() int {
	total := 0
	for _, count := range s.used {
		total += count
	}
	return total
}

func (p hostProjectSlots) Available() int {
	s := p.host
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(0, s.limit-s.total()+s.used[p.key])
}

func (p hostProjectSlots) Take(count int) bool {
	s := p.host
	s.mu.Lock()
	defer s.mu.Unlock()
	if count <= 0 || count > s.limit-s.total() {
		return false
	}
	if s.used == nil {
		s.used = make(map[string]int)
	}
	s.used[p.key] += count
	return true
}

func (p hostProjectSlots) Give(count int) {
	s := p.host
	s.mu.Lock()
	s.used[p.key] -= count
	if s.used[p.key] == 0 {
		delete(s.used, p.key)
	}
	s.mu.Unlock()
	if s.wake != nil {
		s.wake()
	}
}
