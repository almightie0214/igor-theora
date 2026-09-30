package incident

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type peerSession struct{ Origin, Project, Bearer string }
type processFlowPeer struct {
	session peerSession
	client  *http.Client
}

// PeerCallError exposes bounded diagnostics while retaining the original cause
// for errors.Is/As. The cause may contain private URLs or payloads: never log it.
type PeerCallError struct {
	Route, Stage string
	StatusCode   int
	cause        error
}

func (e *PeerCallError) Error() string {
	reason := "failed"
	var network net.Error
	switch {
	case errors.Is(e.cause, context.Canceled):
		reason = "canceled"
	case errors.Is(e.cause, context.DeadlineExceeded) || errors.As(e.cause, &network) && network.Timeout():
		reason = "timeout"
	case e.StatusCode != 0:
		reason = fmt.Sprintf("HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("Maestro Flow peer %s %s: %s", e.Route, e.Stage, reason)
}

func (e *PeerCallError) Unwrap() error { return e.cause }

func peerCallError(route, stage string, cause error) *PeerCallError {
	if len(route) > 128 || strings.IndexFunc(route, func(r rune) bool { return r != '/' && r != '-' && (r < 'a' || r > 'z') }) >= 0 {
		route = "unknown"
	}
	return &PeerCallError{Route: route, Stage: stage, cause: cause}
}

var errPeerResponseTooLarge = errors.New("Maestro Flow peer response too large")

func (p *processFlowPeer) call(ctx context.Context, route string, input, output any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return peerCallError(route, "encode", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.session.Origin+"/internal/maestro/"+route, bytes.NewReader(raw))
	if err != nil {
		return peerCallError(route, "request", err)
	}
	request.Header.Set("Origin", p.session.Origin)
	request.Header.Set("Authorization", "Bearer "+p.session.Bearer)
	request.Header.Set("Content-Type", "application/json")
	response, err := p.client.Do(request)
	if err != nil {
		return peerCallError(route, "transport", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		err := peerCallError(route, "status", nil)
		err.StatusCode = response.StatusCode
		return err
	}
	raw, err = io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil {
		return peerCallError(route, "read", err)
	}
	if len(raw) > 4<<20 {
		return peerCallError(route, "read", errPeerResponseTooLarge)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return peerCallError(route, "decode", err)
	}
	return nil
}

type peerDelivery struct {
	session peerSession
	err     error
}

// RunProcessPeer consumes the private session stream across Bridge generations.
// Reconciliation errors are semantic observations, never watchdog restart signals.
func (s *ConflictIncidents) RunProcessPeer(ctx context.Context, input io.ReadCloser, logger *slog.Logger, requestTimeout time.Duration) error {
	if requestTimeout <= 0 {
		return errors.New("peer request timeout must be positive")
	}
	ctx, cancel := context.WithCancel(ctx)
	deliveries := make(chan peerDelivery, 1)
	readDone := make(chan struct{})
	go func() { defer close(readDone); decodePeerSessions(ctx, input, deliveries) }()
	defer func() { cancel(); input.Close(); <-readDone }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var peer *processFlowPeer
	defer func() {
		if peer != nil {
			peer.client.CloseIdleConnections()
		}
	}()
	lastError := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case delivery := <-deliveries:
			if delivery.err != nil {
				return delivery.err
			}
			if !validPeerSession(delivery.session) {
				return errors.New("invalid private Maestro peer session")
			}
			if peer != nil {
				peer.client.CloseIdleConnections()
			}
			peer = &processFlowPeer{session: delivery.session, client: &http.Client{Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
			logger.Info("Maestro Flow peer connected", "event", "maestro_peer_connected", "project", delivery.session.Project, "origin", delivery.session.Origin)
		case <-ticker.C:
		}
		if peer == nil {
			continue
		}
		err := s.reconcileProcessPeer(ctx, peer)
		message := ""
		if err != nil {
			message = err.Error()
		}
		if message != lastError {
			logger.Info("Maestro conflict observation", "event", "maestro_conflict_observation", "error", message)
			lastError = message
		}
	}
}

func decodePeerSessions(ctx context.Context, input io.Reader, out chan<- peerDelivery) {
	d := json.NewDecoder(input)
	for {
		var delivery peerDelivery
		delivery.err = d.Decode(&delivery.session)
		select {
		case out <- delivery:
		case <-ctx.Done():
			return
		}
		if delivery.err != nil {
			return
		}
	}
}

func validPeerSession(s peerSession) bool {
	u, err := url.Parse(s.Origin)
	return err == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && s.Project != "" && len(s.Bearer) >= 16
}

func (s *ConflictIncidents) reconcileProcessPeer(ctx context.Context, peer *processFlowPeer) error {
	var projects []flow.ProjectKey
	if err := peer.call(ctx, "projects", struct{ Project string }{peer.session.Project}, &projects); err != nil {
		return err
	}
	var result error
	for _, project := range projects {
		result = errors.Join(result, s.reconcilePeerProject(ctx, peer, project))
	}
	return result
}

func (s *ConflictIncidents) reconcilePeerProject(ctx context.Context, peer *processFlowPeer, project flow.ProjectKey) error {
	reconcileErr := s.ReconcileInvestigations(ctx, peer, project)
	data, err := s.QueryProject(ctx, project)
	if err != nil {
		return errors.Join(reconcileErr, err)
	}
	err = peer.call(ctx, "observations", struct {
		Project flow.ProjectKey
		Data    []Observation
	}{project, data}, &struct{}{})
	return errors.Join(reconcileErr, err)
}
