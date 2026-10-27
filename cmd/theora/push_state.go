package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

type pushDevice struct {
	ID       string `json:"id"`
	Origin   string `json:"origin"`
	Endpoint string `json:"endpoint"`
	Start    int64  `json:"start"`
}
type pushConfig struct {
	Key     string       `json:"key"`
	Devices []pushDevice `json:"devices"`
}
type pushNotice struct {
	Seq     int64  `json:"seq"`
	Key     string `json:"key"`
	Project string `json:"project"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	URL     string `json:"url"`
	Target  string `json:"target,omitempty"`
}
type pushData struct {
	Seq       int64            `json:"seq"`
	Keys      map[string]bool  `json:"keys"`
	Journal   []pushNotice     `json:"journal"`
	Positions map[string]int64 `json:"positions"`
}
type pushFlight struct {
	cancel context.CancelFunc
	done   chan struct{}
}
type pushStore struct {
	mu        sync.Mutex
	home      string
	transport http.RoundTripper
	write     func(string, any) error
	flights   map[string]map[*pushFlight]bool
}

func newPushStore(home string) *pushStore {
	return &pushStore{home: home, write: pushWrite, flights: make(map[string]map[*pushFlight]bool)}
}
func pushID(origin, endpoint string) string {
	sum := sha256.Sum256([]byte(origin + "\x00" + endpoint))
	return hex.EncodeToString(sum[:])
}
func pushRead(path string, out any) (bool, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, errors.New("push state read failed")
	}
	if json.Unmarshal(b, out) != nil || len(b) == 0 || string(b) == "null" {
		return false, errors.New("invalid push state")
	}
	return true, nil
}
func pushWrite(path string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return errors.New("push state encoding failed")
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return errors.New("push state write failed")
	}
	f, err := os.CreateTemp(dir, ".push-*")
	if err != nil {
		return errors.New("push state write failed")
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		return errors.New("push state write failed")
	}
	return nil
}
func (p *pushStore) config() (pushConfig, *ecdsa.PrivateKey, error) {
	var c pushConfig
	exists, err := pushRead(filepath.Join(p.home, "config", "push.json"), &c)
	if err != nil {
		return c, nil, err
	}
	var key *ecdsa.PrivateKey
	if !exists {
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return c, nil, errors.New("push key creation failed")
		}
		c.Key = base64.RawURLEncoding.EncodeToString(key.D.FillBytes(make([]byte, 32)))
	} else {
		b, e := base64.RawURLEncoding.DecodeString(c.Key)
		d := new(big.Int).SetBytes(b)
		if e != nil || len(b) != 32 || d.Sign() <= 0 || d.Cmp(elliptic.P256().Params().N) >= 0 {
			return c, nil, errors.New("invalid push state")
		}
		x, y := elliptic.P256().ScalarBaseMult(b)
		key = &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, D: d}
	}
	seen := map[string]bool{}
	for _, d := range c.Devices {
		_, e := pushEndpoint(d.Endpoint)
		if e != nil || !pushOriginValid(d.Origin) || d.ID != pushID(d.Origin, d.Endpoint) || d.Start < 0 || seen[d.ID] {
			return c, nil, errors.New("invalid push state")
		}
		seen[d.ID] = true
	}
	return c, key, nil
}
func (p *pushStore) data() (pushData, error) {
	var d pushData
	exists, err := pushRead(filepath.Join(p.home, "data", "push.json"), &d)
	if err != nil {
		return d, err
	}
	if !exists {
		return pushData{Keys: map[string]bool{}, Positions: map[string]int64{}}, nil
	}
	if d.Seq < 0 || d.Keys == nil || d.Positions == nil {
		return d, errors.New("invalid push state")
	}
	var last int64
	for _, n := range d.Journal {
		if n.Seq <= last || n.Seq > d.Seq {
			return d, errors.New("invalid push state")
		}
		last = n.Seq
	}
	for _, pos := range d.Positions {
		if pos < 0 || pos > d.Seq {
			return d, errors.New("invalid push state")
		}
	}
	return d, nil
}
func (p *pushStore) saveConfig(c pushConfig) error {
	return p.write(filepath.Join(p.home, "config", "push.json"), c)
}
func (p *pushStore) saveData(d pushData) error {
	return p.write(filepath.Join(p.home, "data", "push.json"), d)
}
