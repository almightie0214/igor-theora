package incident

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type peerSession struct{ Origin, Project, Bearer string }
type processFlowPeer struct {
	session peerSession
	client  *http.Client
}

func (p *processFlowPeer) call(ctx context.Context, route string, input, output any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.session.Origin+"/internal/maestro/"+route, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	request.Header.Set("Origin", p.session.Origin)
	request.Header.Set("Authorization", "Bearer "+p.session.Bearer)
	request.Header.Set("Content-Type", "application/json")
	response, err := p.client.Do(request)
	if err != nil {
		return errors.New("Maestro Flow peer unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Maestro Flow peer rejected %s: HTTP %d", route, response.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return errors.New("Maestro Flow peer response incomplete")
	}
	return json.Unmarshal(raw, output)
}

func (p *processFlowPeer) QueryIntegrationConflicts(ctx context.Context, project flow.ProjectKey, unacknowledged bool) (out []flow.IntegrationConflictNotification, err error) {
	err = p.call(ctx, "conflicts", struct {
		Project        flow.ProjectKey
		Unacknowledged bool
	}{project, unacknowledged}, &out)
	return
}
func (p *processFlowPeer) QueryBundle(ctx context.Context, project flow.ProjectKey, goal flow.GoalID, revision uint64) (out flow.GoalBundle, err error) {
	err = p.call(ctx, "bundle", struct {
		Project  flow.ProjectKey
		Goal     flow.GoalID
		Revision uint64
	}{project, goal, revision}, &out)
	return
}
func (p *processFlowPeer) RequestConflictAnalysis(ctx context.Context, c flow.RequestConflictAnalysisCommand) (out flow.ConflictAnalysisReceipt, err error) {
	err = p.call(ctx, "analysis/request", c, &out)
	return
}
func (p *processFlowPeer) QueryConflictAnalysis(ctx context.Context, project flow.ProjectKey, source string) (out flow.ConflictAnalysisQuery, err error) {
	err = p.call(ctx, "analysis/query", struct {
		Project flow.ProjectKey
		Command string
	}{project, source}, &out)
	return
}
func (p *processFlowPeer) ApplyConflictRepair(ctx context.Context, c flow.ConflictRepairCommand) (out flow.ConflictRepairReceipt, err error) {
	err = p.call(ctx, "repair/apply", c, &out)
	return
}

type peerDelivery struct {
	session peerSession
	err     error
}

// RunProcessPeer consumes the private session stream across Bridge generations.
// Reconciliation errors are semantic observations, never watchdog restart signals.
func (s *ConflictIncidents) RunProcessPeer(ctx context.Context, input io.ReadCloser, logger *slog.Logger) error {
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
			peer = &processFlowPeer{session: delivery.session, client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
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
	project := flow.ProjectKey(peer.session.Project)
	reconcileErr := s.Reconcile(ctx, peer, project)
	reconcileErr = errors.Join(reconcileErr, s.ReconcileInvestigations(ctx, peer, project))
	reconcileErr = errors.Join(reconcileErr, s.ReconcilePrerequisites(ctx, peer, project))
	if !errors.Is(reconcileErr, ErrConflictIncident) {
		reconcileErr = errors.Join(reconcileErr, s.ReconcileRepairs(ctx, peer, project))
	}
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
