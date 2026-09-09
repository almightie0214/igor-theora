package bridge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sync"

	"github.com/almightie0214/igor-theora/internal/studio"
)

type operatorAcquisition interface {
	Begin(context.Context, studio.AccountID, uint64) (studio.OAuthLogin, error)
	Status(string) studio.OAuthAttemptStatus
	Cancel(string) studio.OAuthAttemptStatus
	Close()
}

// OperatorCommands is one local operator session, not a server or model Tool.
// The host delivers the returned bearer exclusively to its trusted operator,
// never via URL, logging, browser storage, or a public bootstrap endpoint.
type OperatorCommands struct {
	mu           sync.Mutex
	store        *studio.Store
	acquisition  operatorAcquisition
	origin, host string
	token        [32]byte
	namespace    string
	requests     map[string]bool
	attempts     map[string]bool
	closed       bool
}

type operatorCommand struct {
	RequestID   string
	Action      string
	Account     studio.AccountID
	Revision    uint64
	Name        string
	Attempt     string
	Concurrency uint32
	Priority    int
}

// NewOperatorCommands composes the verified Studio boundary. The caller owns
// authenticated operator delivery and must close/join it before Store shutdown.
func NewOperatorCommands(store *studio.Store, origin string) (*OperatorCommands, string, error) {
	return newOperatorCommands(store, nil, origin)
}

func newOperatorCommands(store *studio.Store, acquisition operatorAcquisition, origin string) (*OperatorCommands, string, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, "", studio.ErrUnavailable
	}
	if u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.String() != "http://"+u.Host {
		return nil, "", studio.ErrUnavailable
	}
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return nil, "", studio.ErrUnavailable
	}
	token := hex.EncodeToString(secret[:])
	if _, err = rand.Read(secret[:]); err != nil {
		return nil, "", studio.ErrUnavailable
	}
	h := &OperatorCommands{store: store, acquisition: acquisition, origin: origin, host: u.Host, token: sha256.Sum256([]byte(token)), namespace: hex.EncodeToString(secret[:]), requests: map[string]bool{}, attempts: map[string]bool{}}
	return h, token, nil
}

func (h *OperatorCommands) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.acquisition != nil {
		h.acquisition.Close()
	}
}

func (h *OperatorCommands) authorized(r *http.Request) bool {
	// The bearer itself is never retained; compare fixed-size hashes.
	auth := r.Header.Get("Authorization")
	if len(auth) != 71 || auth[:7] != "Bearer " {
		return false
	}
	got := sha256.Sum256([]byte(auth[7:]))
	return subtle.ConstantTimeCompare(got[:], h.token[:]) == 1
}

func (h *OperatorCommands) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !h.authorized(r) {
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Host != h.host || r.Header.Get("Origin") != h.origin {
		http.Error(w, "origin denied", 403)
		return
	}
	if r.Method != "POST" || r.URL.Path != "/operator/accounts" || r.URL.RawQuery != "" {
		http.Error(w, "invalid command route", 400)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "JSON required", 415)
		return
	}
	var c operatorCommand
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		http.Error(w, "invalid command", 400)
		return
	}
	if d.Decode(new(any)) != io.EOF || !operatorRequestID(c.RequestID) {
		http.Error(w, "invalid command", 400)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		http.Error(w, "session closed", 410)
		return
	}
	h.execute(w, r, c)
}

func operatorRequestID(id string) bool {
	if len(id) == 0 || len(id) > 100 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func (h *OperatorCommands) execute(w http.ResponseWriter, r *http.Request, c operatorCommand) {
	if h.requests[c.RequestID] {
		http.Error(w, "command consumed; query safe status", 409)
		return
	}
	if len(h.requests) >= 1024 {
		http.Error(w, "session command limit", 429)
		return
	}
	h.requests[c.RequestID] = true
	var out any
	var err error
	switch c.Action {
	case "begin", "status", "cancel":
		out, err = h.loginCommand(r.Context(), c)
	case "refresh", "observe", "configure":
		out, err = h.observeCommand(r.Context(), c)
	case "disable", "disconnect":
		out, err = h.store.AccountLifecycle(r.Context(), studio.AccountLifecycleCommand{Command: "operator-" + h.namespace + "-" + c.RequestID, ID: c.Account, ExpectedRevision: c.Revision, Action: c.Action})
	case "list":
		out, err = h.store.OperatorAccounts(r.Context())
	case "create", "rename":
		command := studio.OperatorAccountCommand{Command: "operator-" + h.namespace + "-" + c.RequestID, ID: c.Account, ExpectedRevision: c.Revision, Name: c.Name}
		if c.Action == "create" {
			out, err = h.store.CreateOAuthAccount(r.Context(), command)
		} else {
			out, err = h.store.RenameAccount(r.Context(), command)
		}
	default:
		http.Error(w, "unknown command", 400)
		return
	}
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, studio.ErrUnavailable) {
			status = http.StatusServiceUnavailable
		}
		if err == errForeignAttempt {
			status = http.StatusNotFound
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
