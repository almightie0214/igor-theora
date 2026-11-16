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

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

type pushDevice struct {
	ID       string `json:"id"`
	Origin   string `json:"origin"`
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}
type pushConfig struct {
	Key     string       `json:"key"`
	Devices []pushDevice `json:"devices"`
}
type pushNotice struct {
	Chat     int64  `json:"-"`
	Title    string `json:"-"`
	Text     string `json:"-"`
	Baseline bool   `json:"-"`
	Key      string `json:"key"`
	Project  string `json:"project"`
}
type pushData struct {
	Keys map[string]bool `json:"keys"`
}
type pushMessage struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag"`
}
type pushFlight struct {
	cancel context.CancelFunc
	done   chan struct{}
	ctx    context.Context
	queue  []pushMessage
	active *pushMessage
}
type pushStore struct {
	mu        sync.Mutex
	home      string
	transport http.RoundTripper
	write     func(string, any) error
	flights   map[string]map[*pushFlight]bool
	outbox    []pushMessage
}

func newPushStore(home string) *pushStore {
	return &pushStore{home: home, write: pushWrite, flights: make(map[string]map[*pushFlight]bool)}
}
func pushID(origin, endpoint string) string {
	sum := sha256.Sum256([]byte(origin + "\x00" + endpoint))
	return hex.EncodeToString(sum[:])
}
func pushRead(path string, out any) (bool, error) {
	b, err := fileio.ReadFile(path)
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
	if err := writeConfigJSON(filepath.Dir(path), filepath.Base(path), value); err != nil {
		return errors.New("push state write failed")
	}
	return nil
}
func (p *pushStore) configPath() string {
	return filepath.Join(config.SecretsIn(p.home), "push.json")
}
func (p *pushStore) config() (pushConfig, *ecdsa.PrivateKey, error) {
	var c pushConfig
	exists, err := pushRead(p.configPath(), &c)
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
		_, _, keyErr := pushKeys(d.P256dh, d.Auth)
		if e != nil || keyErr != nil || !pushOriginValid(d.Origin) || d.ID != pushID(d.Origin, d.Endpoint) || seen[d.ID] {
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
		return pushData{Keys: map[string]bool{}}, nil
	}
	if d.Keys == nil {
		return d, errors.New("invalid push state")
	}
	return d, nil
}
func (p *pushStore) saveConfig(c pushConfig) error {
	return p.write(p.configPath(), c)
}
func (p *pushStore) saveData(d pushData) error {
	return p.write(filepath.Join(p.home, "data", "push.json"), d)
}
