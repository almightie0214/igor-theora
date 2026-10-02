package bridge

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localProjectStreamQuery struct{ Project flow.ProjectKey }

// This uses the same authenticated admission, stream cap, shutdown and bounded
// writes as Task logs. It has no cursor or owner records: ready reloads snapshots and changed
// identifies only the visible projection categories to query.
func (h *LocalAPI) serveProjectStream(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/project/changes/stream" {
		return false
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "unknown route", http.StatusNotFound)
		return true
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return true
	}
	q, status := decodeProjectStreamQuery(w, r)
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return true
	}
	if q.Project != h.config.Project {
		http.Error(w, "Project denied", http.StatusForbidden)
		return true
	}
	stream, status := h.admitRunLogStream(r.Context())
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return true
	}
	defer h.finishRunLogStream(stream)
	h.streamProjectChanges(w, stream)
	return true
}

func decodeProjectStreamQuery(w http.ResponseWriter, r *http.Request) (localProjectStreamQuery, int) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return localProjectStreamQuery{}, http.StatusUnsupportedMediaType
	}
	var q localProjectStreamQuery
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, localRunLogStreamBytes))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&q); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return q, http.StatusRequestEntityTooLarge
		}
		return q, http.StatusBadRequest
	}
	if decoder.Decode(new(any)) != io.EOF {
		return q, http.StatusBadRequest
	}
	return q, 0
}

func (h *LocalAPI) streamProjectChanges(w http.ResponseWriter, stream *localRunLogStream) {
	flowChanged, cancelFlow, err := h.streamRT.root.flow.SubscribeMetadataChanges()
	if err != nil {
		h.projectStreamError(w, stream, err)
		return
	}
	defer cancelFlow()
	crewChanged, cancelCrew, err := h.streamRT.root.crew.SubscribeMetadataChanges()
	if err != nil {
		h.projectStreamError(w, stream, err)
		return
	}
	defer cancelCrew()
	studioChanged, cancelStudio, err := h.streamRT.agents.store.SubscribeMetadataChanges()
	if err != nil {
		h.projectStreamError(w, stream, err)
		return
	}
	defer cancelStudio()
	var sessionChanged <-chan struct{}
	if h.metadataSession != nil {
		sessionChanged = h.metadataSession.metadata.observe()
	}
	beginRunLogStream(w)
	if writeRunLogServerClosing(w, stream, false) {
		return
	}
	if writeRunLogBytes(w, []byte("event: ready\ndata: {}\n\n")) != nil {
		return
	}
	h.deliverProjectChanges(w, stream, flowChanged, crewChanged, studioChanged, sessionChanged)
}

func (h *LocalAPI) projectStreamError(w http.ResponseWriter, stream *localRunLogStream, err error) {
	if !writeRunLogServerClosing(w, stream, true) {
		localAPIError(w, err, true)
	}
}

func (h *LocalAPI) deliverProjectChanges(w http.ResponseWriter, stream *localRunLogStream, flowChanged, crewChanged <-chan struct{}, studioChanged <-chan studio.MetadataChange, sessionChanged <-chan struct{}) {
	heartbeat := time.NewTicker(localRunLogHeartbeatTime)
	defer heartbeat.Stop()
	for {
		if writeRunLogServerClosing(w, stream, false) {
			return
		}
		var scopes projectChanges
		select {
		case <-stream.closing:
			_ = writeRunLogServerClosing(w, stream, false)
			return
		case <-stream.context.Done():
			_ = writeRunLogServerClosing(w, stream, false)
			return
		case _, ok := <-flowChanged:
			scopes = projectFlow
			if !ok {
				return
			}
		case _, ok := <-crewChanged:
			scopes = projectCrew
			if !ok {
				return
			}
		case change, ok := <-studioChanged:
			scopes = projectChanges(change) << 2
			if !ok {
				return
			}
		case <-sessionChanged:
			scopes = projectSession
			// Re-arm before writing: a change during the write remains observable.
			sessionChanged = h.metadataSession.metadata.observe()
		case <-heartbeat.C:
			if writeRunLogBytes(w, []byte(": heartbeat\n\n")) != nil {
				return
			}
			continue
		}
		scopes = pendingProjectChanges(scopes, flowChanged, crewChanged, studioChanged)
		if writeRunLogBytes(w, scopes.frame()) != nil {
			return
		}
	}
}

// The existing bounded dirty signal retains only projection categories.
// No IDs, counts, credentials, event history or snapshot data cross this stream.
type projectChanges uint8

const (
	projectFlow projectChanges = 1 << iota
	projectCrew
	projectStudio
	projectAccounts
	projectRotation
	projectSession
)

func pendingProjectChanges(scopes projectChanges, flowChanged, crewChanged <-chan struct{}, studioChanged <-chan studio.MetadataChange) projectChanges {
	select {
	case <-flowChanged:
		scopes |= projectFlow
	default:
	}
	select {
	case <-crewChanged:
		scopes |= projectCrew
	default:
	}
	select {
	case change := <-studioChanged:
		scopes |= projectChanges(change) << 2
	default:
	}
	return scopes
}

func (scopes projectChanges) frame() []byte {
	names := []string{}
	for i, name := range []string{"flow", "crew", "studio", "accounts", "rotation", "session"} {
		if scopes&(1<<i) != 0 {
			names = append(names, name)
		}
	}
	data, _ := json.Marshal(struct{ Scopes []string }{names})
	return append(append([]byte("event: changed\ndata: "), data...), '\n', '\n')
}
