package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

const (
	localAPIMaxStreams       = 8
	localRunLogStreamBytes   = 4096
	localRunLogWriteTimeout  = 2 * time.Second
	localRunLogHeartbeatTime = 10 * time.Second
)

type localRunLogStreamQuery struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Task    flow.TaskID
	Scope   string
	After   string
	Cursor  string
}

type localRunLogStream struct {
	context     context.Context
	cancel      context.CancelFunc
	closing     chan struct{}
	done        chan struct{}
	closingOnce sync.Once
	finished    sync.Once
}

func (s *localRunLogStream) signalClose() { s.closingOnce.Do(func() { close(s.closing) }) }

func (h *LocalAPI) serveRunLogStream(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/run/logs/stream" {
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
	q, status := decodeRunLogStreamQuery(w, r)
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return true
	}
	if q.Project != h.config.Project {
		http.Error(w, "Project denied", http.StatusForbidden)
		return true
	}
	position, cursorOK := int64(0), true
	if q.Cursor == "" {
		var err error
		position, err = parseRunLogPosition(q.After)
		if err != nil {
			http.Error(w, "invalid stream cursor", http.StatusBadRequest)
			return true
		}
	} else {
		position, cursorOK = h.openRunLogCursor(q)
	}
	stream, status := h.admitRunLogStream(r.Context())
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return true
	}
	defer h.finishRunLogStream(stream)
	if !cursorOK {
		beginRunLogStream(w)
		_ = writeRunLogEvent(w, "scope_reset", struct{}{})
		return true
	}
	h.streamRunLogs(w, stream.context, stream, q, position)
	return true
}

func decodeRunLogStreamQuery(w http.ResponseWriter, r *http.Request) (localRunLogStreamQuery, int) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return localRunLogStreamQuery{}, http.StatusUnsupportedMediaType
	}
	var q localRunLogStreamQuery
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, localRunLogStreamBytes))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&q); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return localRunLogStreamQuery{}, http.StatusRequestEntityTooLarge
		}
		return localRunLogStreamQuery{}, http.StatusBadRequest
	}
	if decoder.Decode(new(any)) != io.EOF || !validRunLogStreamQuery(q) {
		return localRunLogStreamQuery{}, http.StatusBadRequest
	}
	return q, 0
}

func validRunLogStreamQuery(q localRunLogStreamQuery) bool {
	if !localOwnerIdentity(string(q.Goal)) || !localOwnerIdentity(string(q.Task)) || len(q.Scope) != sha256.Size*2 {
		return false
	}
	if _, err := hex.DecodeString(q.Scope); err != nil {
		return false
	}
	if (q.After == "") == (q.Cursor == "") {
		return false
	}
	return q.Cursor == "" || validRunLogCursorSyntax(q.Cursor)
}

func (h *LocalAPI) admitRunLogStream(parent context.Context) (*localRunLogStream, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, http.StatusGone
	}
	if len(h.streams) >= localAPIMaxStreams {
		return nil, http.StatusTooManyRequests
	}
	streamContext, cancel := context.WithCancel(parent)
	stream := &localRunLogStream{context: streamContext, cancel: cancel, closing: make(chan struct{}), done: make(chan struct{})}
	h.streams[stream] = struct{}{}
	return stream, 0
}

func (h *LocalAPI) finishRunLogStream(stream *localRunLogStream) {
	stream.finished.Do(func() {
		stream.cancel()
		h.mu.Lock()
		delete(h.streams, stream)
		h.mu.Unlock()
		close(stream.done)
	})
}

func beginRunLogStream(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
}

func (h *LocalAPI) streamRunLogs(w http.ResponseWriter, ctx context.Context, stream *localRunLogStream, q localRunLogStreamQuery, after int64) {
	receipt, err := h.streamRunLogReceipt(ctx, q, flow.TaskLineageReceipt{})
	if err != nil {
		if writeRunLogServerClosing(w, stream, true) {
			return
		}
		localAPIError(w, err, true)
		return
	}
	if q.Scope != runLogScope(receipt) {
		beginRunLogStream(w)
		_ = writeRunLogEvent(w, "scope_reset", struct{}{})
		return
	}
	subscription, high, err := h.streamRT.agents.store.SubscribeProjectRunLog(ctx, string(q.Project), runLogsResponseBytes)
	if err != nil {
		if writeRunLogServerClosing(w, stream, true) {
			return
		}
		localAPIError(w, err, true)
		return
	}
	defer func() { subscription.Cancel(); subscription.Wait() }()
	if after > high {
		if writeRunLogServerClosing(w, stream, true) {
			return
		}
		http.Error(w, "invalid stream cursor", http.StatusBadRequest)
		return
	}
	if _, err = h.streamRunLogReceipt(ctx, q, receipt); err != nil {
		beginRunLogStream(w)
		if !writeRunLogServerClosing(w, stream, false) {
			_ = writeRunLogEvent(w, "scope_reset", struct{}{})
		}
		return
	}
	candidates, issues, err := h.streamRunLogCandidates(ctx, q, receipt)
	if err != nil {
		if writeRunLogServerClosing(w, stream, true) {
			return
		}
		localAPIError(w, err, true)
		return
	}
	beginRunLogStream(w)
	current := after
	if current, err = h.writeRunLogReplay(w, ctx, q, candidates, current, high); err != nil {
		_ = writeRunLogServerClosing(w, stream, false)
		return
	}
	if streamClosing(stream) {
		_ = writeRunLogEvent(w, "server_closing", struct{}{})
		return
	}
	if err = h.writeRunLogReady(w, q, high); err != nil {
		return
	}
	h.deliverRunLogStream(w, ctx, stream, subscription, q, receipt, high, runLogCandidateSet(candidates, issues))
}

func writeRunLogServerClosing(w http.ResponseWriter, stream *localRunLogStream, start bool) bool {
	if !streamClosing(stream) {
		return false
	}
	if start {
		beginRunLogStream(w)
	}
	_ = writeRunLogEvent(w, "server_closing", struct{}{})
	return true
}

func (h *LocalAPI) deliverRunLogStream(w http.ResponseWriter, ctx context.Context, stream *localRunLogStream, subscription *studio.RunLogSubscription, q localRunLogStreamQuery, receipt flow.TaskLineageReceipt, current int64, allowed map[studio.AgentRunID]bool) {
	heartbeat := time.NewTicker(localRunLogHeartbeatTime)
	defer heartbeat.Stop()
	for {
		if streamClosing(stream) {
			_ = writeRunLogEvent(w, "server_closing", struct{}{})
			return
		}
		select {
		case <-stream.closing:
			_ = writeRunLogEvent(w, "server_closing", struct{}{})
			return
		case <-ctx.Done():
			if streamClosing(stream) {
				_ = writeRunLogEvent(w, "server_closing", struct{}{})
			}
			return
		case publication, ok := <-subscription.Events():
			if !ok {
				return
			}
			next, stop := h.deliverRunLogPublication(w, ctx, q, receipt, current, publication, allowed)
			if stop {
				return
			}
			current = next
		case <-heartbeat.C:
			if writeRunLogBytes(w, []byte(": heartbeat\n\n")) != nil {
				return
			}
		}
	}
}

func (h *LocalAPI) deliverRunLogPublication(w http.ResponseWriter, ctx context.Context, q localRunLogStreamQuery, receipt flow.TaskLineageReceipt, current int64, publication studio.RunLogPublication, allowed map[studio.AgentRunID]bool) (int64, bool) {
	if publication.CatchUpRequired {
		_ = writeRunLogEvent(w, "catch_up_required", struct{ Cursor string }{h.sealRunLogCursor(q, current)})
		return current, true
	}
	verified, err := h.streamRunLogReceipt(ctx, q, receipt)
	if err != nil {
		_ = writeRunLogEvent(w, "scope_reset", struct{}{})
		return current, true
	}
	if publication.Batch.Target == "task_input" {
		err = h.writeTaskInputReplay(w, ctx, q, current, publication.Through)
		if err == nil {
			err = h.writeRunLogReady(w, q, publication.Through)
		}
		return publication.Through, err != nil
	}
	permitted, known := allowed[publication.Batch.Run]
	if !known {
		candidates, issues, candidateErr := h.streamRunLogCandidates(ctx, q, verified)
		if candidateErr != nil {
			_ = writeRunLogEvent(w, "catch_up_required", struct{ Cursor string }{h.sealRunLogCursor(q, current)})
			return current, true
		}
		if runLogCandidateHasIssue(issues, publication.Batch.Run) {
			_ = writeRunLogEvent(w, "scope_reset", struct{}{})
			return current, true
		}
		permitted = runLogCandidateAllowed(candidates, publication.Batch.Run)
		allowed[publication.Batch.Run] = permitted
		if permitted {
			_ = writeRunLogEvent(w, "scope_reset", struct{}{})
			return current, true
		}
	}
	if permitted {
		err = h.writeRunLogBatch(w, q, publication.Batch)
	} else {
		err = h.writeRunLogReady(w, q, publication.Through)
	}
	return publication.Through, err != nil
}

func streamClosing(stream *localRunLogStream) bool {
	select {
	case <-stream.closing:
		return true
	default:
		return false
	}
}

func (h *LocalAPI) streamRunLogReceipt(ctx context.Context, q localRunLogStreamQuery, prior flow.TaskLineageReceipt) (flow.TaskLineageReceipt, error) {
	receipt, err := h.streamRT.root.flow.QueryTaskLineage(ctx, q.Project, q.Goal, q.Task)
	if err != nil {
		return flow.TaskLineageReceipt{}, err
	}
	if prior.Project != "" && !sameTaskLineage(prior, receipt) {
		return flow.TaskLineageReceipt{}, errRunLogScopeChanged
	}
	return receipt, nil
}

func runLogCandidateAllowed(candidates []studio.RunLogCandidate, run studio.AgentRunID) bool {
	for _, candidate := range candidates {
		if candidate.Manifest.ID == run {
			return true
		}
	}
	return false
}

func runLogCandidateSet(candidates []studio.RunLogCandidate, issues []localRunLogIssue) map[studio.AgentRunID]bool {
	allowed := make(map[studio.AgentRunID]bool, len(candidates)+len(issues))
	for _, issue := range issues {
		allowed[issue.Run] = false
	}
	for _, candidate := range candidates {
		allowed[candidate.Manifest.ID] = true
	}
	return allowed
}

func (h *LocalAPI) writeRunLogReplay(w http.ResponseWriter, ctx context.Context, q localRunLogStreamQuery, candidates []studio.RunLogCandidate, after, through int64) (int64, error) {
	if len(candidates) == 0 {
		return through, h.writeTaskInputReplay(w, ctx, q, after, through)
	}
	sources := make([]studio.RunLogReplaySource, len(candidates))
	for current := after; ; {
		for i, candidate := range candidates {
			sources[i] = studio.RunLogReplaySource{Candidate: candidate, After: current}
		}
		inputs, boundary, inputMore, err := taskInputLogPage(ctx, h.streamRT, localLogsQuery{Project: q.Project, Goal: q.Goal, Task: q.Task}, current, through)
		if err != nil {
			return current, err
		}
		page, err := h.streamRT.agents.store.ReplayRunLogs(ctx, sources, boundary, runLogsResponseBytes)
		if err != nil {
			return current, err
		}
		if err = h.writeTaskTimelineReplay(w, q, inputs, page); err != nil {
			return current, err
		}
		if !page.More && !inputMore {
			return through, nil
		}
		if page.Through <= current {
			return current, studio.ErrConflict
		}
		current = page.Through
	}
}

func (h *LocalAPI) writeRunLogBatch(w http.ResponseWriter, q localRunLogStreamQuery, batch studio.RunLogBatch) error {
	return writeRunLogEvent(w, "batch", struct {
		Cursor string
		Batch  localRunLogBatch
	}{h.sealRunLogCursor(q, batch.Sequence), publicRunLogBatch(batch)})
}

func (h *LocalAPI) writeRunLogReady(w http.ResponseWriter, q localRunLogStreamQuery, through int64) error {
	return writeRunLogEvent(w, "ready", struct {
		Cursor  string
		Through string
	}{h.sealRunLogCursor(q, through), formatRunLogPosition(through)})
}

func writeRunLogEvent(w http.ResponseWriter, event string, data any) error {
	if event != "input" && event != "batch" && event != "ready" && event != "scope_reset" && event != "catch_up_required" && event != "server_closing" {
		return errLocalJSON
	}
	raw, err := json.Marshal(data)
	if err != nil || !utf8.Valid(raw) || bytes.ContainsAny(raw, "\r\n") {
		return errors.Join(errLocalJSON, err)
	}
	frame := make([]byte, 0, len(event)+len(raw)+16)
	frame = append(frame, "event: "...)
	frame = append(frame, event...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, raw...)
	frame = append(frame, '\n', '\n')
	return writeRunLogBytes(w, frame)
}

func writeRunLogBytes(w http.ResponseWriter, payload []byte) (err error) {
	controller := http.NewResponseController(w)
	deadlineSet := false
	if setErr := controller.SetWriteDeadline(time.Now().Add(localRunLogWriteTimeout)); setErr == nil {
		deadlineSet = true
	} else if !errors.Is(setErr, http.ErrNotSupported) {
		return setErr
	}
	defer func() {
		if !deadlineSet {
			return
		}
		if clearErr := controller.SetWriteDeadline(time.Time{}); clearErr != nil && !errors.Is(clearErr, http.ErrNotSupported) {
			err = errors.Join(err, clearErr)
		}
	}()
	if _, err = w.Write(payload); err != nil {
		return err
	}
	if err = controller.Flush(); errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}
