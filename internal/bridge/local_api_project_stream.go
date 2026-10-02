package bridge

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type localProjectStreamQuery struct{ Project flow.ProjectKey }

// This uses the same authenticated admission, stream cap, shutdown and bounded
// writes as Task logs. It has no cursor or owner payload: ready and changed both
// tell the client to query its visible canonical projections.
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

func (h *LocalAPI) deliverProjectChanges(w http.ResponseWriter, stream *localRunLogStream, flowChanged, crewChanged, studioChanged, sessionChanged <-chan struct{}) {
	heartbeat := time.NewTicker(localRunLogHeartbeatTime)
	defer heartbeat.Stop()
	for {
		if writeRunLogServerClosing(w, stream, false) {
			return
		}
		select {
		case <-stream.closing:
			_ = writeRunLogServerClosing(w, stream, false)
			return
		case <-stream.context.Done():
			_ = writeRunLogServerClosing(w, stream, false)
			return
		case _, ok := <-flowChanged:
			if !ok {
				return
			}
		case _, ok := <-crewChanged:
			if !ok {
				return
			}
		case _, ok := <-studioChanged:
			if !ok {
				return
			}
		case <-sessionChanged:
			// Re-arm before writing: a change during the write remains observable.
			sessionChanged = h.metadataSession.metadata.observe()
		case <-heartbeat.C:
			if writeRunLogBytes(w, []byte(": heartbeat\n\n")) != nil {
				return
			}
			continue
		}
		// Each owner channel holds at most one dirty bit. Drain the current burst
		// before writing, so a subsequent commit always leaves a pending wake.
		drainProjectChange(flowChanged)
		drainProjectChange(crewChanged)
		drainProjectChange(studioChanged)
		if writeRunLogBytes(w, []byte("event: changed\ndata: {}\n\n")) != nil {
			return
		}
	}
}

func drainProjectChange(changed <-chan struct{}) {
	select {
	case <-changed:
	default:
	}
}
