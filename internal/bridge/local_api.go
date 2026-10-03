package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/internal/crew"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// LocalAPIConfig is trusted host configuration, never an HTTP command. Authority
// principal is fixed for the session; changing it requires a new session. No
// bearer, credential, resource path or scheduler is client-configured.
type LocalAPIConfig struct {
	// Clients select a source identity; original DB paths are trusted host input.
	PreservedSources map[string]string `json:",omitempty"`
	// TemporaryTools is the host ceiling for explicit per-work user delegations.
	// Empty denies all temporary grants; it never changes default Agent authority.
	TemporaryTools []crew.ToolID
	Development    *ProjectDevelopmentConfig
	// MaestroSession is a private process pipe, never JSON or an HTTP grant.
	MaestroSession io.Writer `json:"-"`
	// Temporary, explicit host opt-in for local development. Never HTTP input.
	LocalAuthBypass bool `json:"-"`
	ListenPort      int  `json:"-"`
	// MaestroQuery is a trusted read-only peer connection. Bridge never opens or
	// migrates Maestro's database. A missing peer is explicitly unavailable.
	MaestroQuery      func(context.Context, flow.ProjectKey) ([]MaestroObservation, error) `json:"-"`
	Project           flow.ProjectKey
	Principal         string
	AuthorityRevision string
}

type localRoute struct {
	// mutation classifies post-command wake and error mapping; it is not authority.
	mutation bool
	execute  func(context.Context, []byte) (any, error)
}

// LocalAPI connects a single configured Project to owner commands. The returned
// bearer must be delivered over a trusted host channel, never URL/log/storage.
// All routes use POST JSON, including read-only queries, to require exact Origin.
type LocalAPI struct {
	mu              sync.RWMutex
	closed          bool
	session         *OperatorCommands
	config          LocalAPIConfig
	routes          map[string]localRoute
	streams         map[*localRunLogStream]struct{}
	streamRT        *bridgeRuntime
	metadataSession *developmentSession
	changed         func()
	acceptProject   func(flow.ProjectKey) bool
}

func (rt *bridgeRuntime) newLocalAPI(c LocalAPIConfig, origin string) (*LocalAPI, string, error) {
	if err := validateLocalAPIConfig(c); err != nil {
		return nil, "", err
	}
	// Detach pointer-valued budgets from the host's configuration.
	bypass, port := c.LocalAuthBypass, c.ListenPort
	sources := maps.Clone(c.PreservedSources)
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return nil, "", err
	}
	c.LocalAuthBypass, c.ListenPort = bypass, port
	c.PreservedSources = sources
	rt.agents.setMaestroQuery(c.Project, c.MaestroQuery)
	session, token, err := NewOperatorCommands(rt.agents.store, origin)
	if err != nil {
		return nil, "", err
	}
	return rt.projectAPI(c, session), token, nil
}

// Project handlers share one authenticated local session and the same owners.
// Only their validated project configuration and execution bindings differ.
func (rt *bridgeRuntime) projectAPI(c LocalAPIConfig, session *OperatorCommands) *LocalAPI {
	h := &LocalAPI{session: session, config: c, routes: make(map[string]localRoute), streams: make(map[*localRunLogStream]struct{})}
	h.flowRoutes(rt.root.flow)
	h.studioRoutes(rt.agents.store)
	h.authoringCaseRoutes(rt.root.flow, rt.agents.store)
	h.authoringCallRoutes(rt.root.crew, rt.agents.store)
	h.accountRoutes(rt.agents.store)
	h.crewRoutes(rt.root.crew, rt.agents.store)
	h.roleSettingsRoutes(rt.root.crew, rt.agents.store)
	h.executionRoutes(rt)
	h.taskInputRoutes(rt)
	h.taskRequirementsRoutes(rt)
	h.resourceRoutes(rt)
	h.temporaryToolRoutes(rt)
	h.preservedSourceRoutes(rt.root)
	return h
}

func validateLocalAPIConfig(c LocalAPIConfig) error {
	if !localOwnerIdentity(string(c.Project)) || !localOwnerIdentity(c.Principal) || !localOwnerIdentity(c.AuthorityRevision) {
		return errors.New("local API requires Project, principal and authority revision")
	}
	if c.ListenPort < 0 || c.ListenPort > 65535 {
		return errors.New("invalid loopback port")
	}
	for source, path := range c.PreservedSources {
		if !localOwnerIdentity(source) || !filepath.IsAbs(path) || strings.ContainsRune(path, '\x00') {
			return errors.New("preserved source requires an identity and absolute original DB path")
		}
	}
	return nil
}

// The shared session must satisfy Studio ProcessCaller/validKey as well as
// Flow's nonblank UTF-8 identity contract. These are owner identities, not HTTP
// request IDs: Unicode and punctuation are valid and must remain unmodified.
func localOwnerIdentity(value string) bool {
	return value != "" && len(value) <= 256 && utf8.ValidString(value) && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n")
}

// BeginClose stops admission and joins long-lived streams without holding the
// admission lock. The server calls it before http.Server.Shutdown.
func (h *LocalAPI) BeginClose() {
	h.mu.Lock()
	h.closed = true
	streams := make([]*localRunLogStream, 0, len(h.streams))
	for stream := range h.streams {
		streams = append(streams, stream)
	}
	h.mu.Unlock()
	for _, stream := range streams {
		stream.signalClose()
		stream.cancel()
	}
	for _, stream := range streams {
		<-stream.done
	}
}

// Close revokes the session after streams and ordinary commands have joined.
func (h *LocalAPI) Close() {
	h.BeginClose()
	h.session.Close()
}

func (h *LocalAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if h.serveShell(w, r) {
		return
	}
	if !h.allowLocalRequest(w, r) {
		return
	}
	if h.serveRunLogStream(w, r) || h.serveProjectStream(w, r) {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		http.Error(w, "session closed", 410)
		return
	}
	if h.serveLocalSession(w, r) {
		return
	}
	route, ok := h.routes[r.URL.Path]
	if !ok || r.URL.RawQuery != "" {
		http.Error(w, "unknown route", 404)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", 405)
		return
	}
	h.serveCommand(w, r, route)
}

func (h *LocalAPI) allowLocalRequest(w http.ResponseWriter, r *http.Request) bool {
	if !h.config.LocalAuthBypass && !h.session.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	if r.Host != h.session.host || r.Header.Get("Origin") != h.session.origin || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "origin denied", http.StatusForbidden)
		return false
	}
	if h.config.LocalAuthBypass && !loopbackPeer(r.RemoteAddr) {
		http.Error(w, "loopback required", http.StatusForbidden)
		return false
	}
	return true
}

func loopbackPeer(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && net.ParseIP(host).IsLoopback()
}

func (h *LocalAPI) serveCommand(w http.ResponseWriter, r *http.Request, route localRoute) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "JSON required", 415)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		http.Error(w, "command too large", 413)
		return
	}
	var scope struct{ Project flow.ProjectKey }
	if !utf8.Valid(raw) || json.Unmarshal(raw, &scope) != nil {
		http.Error(w, "invalid JSON", 400)
		return
	}
	if scope.Project != h.config.Project && (h.acceptProject == nil || !h.acceptProject(scope.Project)) {
		http.Error(w, "Project denied", 403)
		return
	}
	out, err := executeLocalCommand(w, r, route, raw)
	if route.mutation && h.changed != nil {
		h.changed()
	}
	if err != nil {
		localAPIError(w, err, !route.mutation)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// Authentication, route and Project validation precede this call. The private
// peer's total request timeout governs owner work; retain the server's write
// budget for sending the response after that work finishes.
func executeLocalCommand(w http.ResponseWriter, r *http.Request, route localRoute, raw []byte) (out any, err error) {
	if !strings.HasPrefix(r.URL.Path, "/internal/maestro/") {
		return route.execute(r.Context(), raw)
	}
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, err
	}
	defer func() {
		if restoreErr := controller.SetWriteDeadline(time.Now().Add(localAPIWriteTimeout)); restoreErr != nil && !errors.Is(restoreErr, http.ErrNotSupported) {
			err = errors.Join(err, restoreErr)
		}
	}()
	return route.execute(r.Context(), raw)
}

var errLocalJSON = errors.New("invalid command JSON")

// Strict decoding excludes caller authority fields and ambiguous trailing values.
func localCommand[C any](execute func(context.Context, C) (any, error)) func(context.Context, []byte) (any, error) {
	return func(ctx context.Context, raw []byte) (any, error) {
		var c C
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return nil, errLocalJSON
		}
		if d.Decode(new(any)) != io.EOF {
			return nil, errLocalJSON
		}
		return execute(ctx, c)
	}
}

type localQuery struct {
	Project  flow.ProjectKey
	Goal     flow.GoalID
	Revision uint64
	Command  string
	Provider string
}

func (h *LocalAPI) flowCaller() flow.ExecutionControlCaller {
	c := h.config
	return flow.ExecutionControlCaller{Project: c.Project, Principal: c.Principal, Operator: true, AuthorityRevision: c.AuthorityRevision}
}
