package theora

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

func (a *consoleAPI) sessionPath(r *http.Request) (string, bool, error) {
	id, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if err != nil {
		return "", false, &apiError{404, lang.Errorf("없는 세션")}
	}
	return a.db.TranscriptPath(r.PathValue("id"), id)
}
func (a *consoleAPI) reports(r *http.Request) (any, error) {
	path, _, err := a.sessionPath(r)
	if err != nil {
		return nil, err
	}
	return session.ReadReports(r.Context(), path)
}

// sessionEnded tells whether a session writes no more: it ended, or its Task was cut off.
func (a *consoleAPI) sessionEnded(r *http.Request) (path string, ended bool, err error) {
	path, ended, err = a.sessionPath(r)
	if err != nil || ended {
		return path, ended, err
	}
	live, err := a.db.Running(r.PathValue("id"))
	return path, !live, err
}
func (a *consoleAPI) transcript(r *http.Request) (any, error) {
	path, ended, err := a.sessionEnded(r)
	if err != nil {
		return nil, err
	}
	return session.ReadTranscript(r.Context(), path, ended, nil)
}

// talk reads what a session of a Task said and did, on from the place an earlier answer gave.
func (a *consoleAPI) talk(r *http.Request) (any, error) {
	var from int64
	if at := r.URL.Query().Get("from"); at != "" {
		var err error
		if from, err = cursor(at); err != nil {
			return nil, err
		}
	}
	path, ended, err := a.sessionEnded(r)
	if err != nil {
		return nil, err
	}
	return conversation.ReadTalk(r.Context(), path, from, ended)
}
func (a *consoleAPI) talkStep(r *http.Request) (any, error) {
	at, err := cursor(r.PathValue("at"))
	if err != nil {
		return nil, err
	}
	path, _, err := a.sessionPath(r)
	if err != nil {
		return nil, err
	}
	return conversation.TalkStep(r.Context(), path, at)
}

// said is what the parts of a Task told each other through the orchestrator.
func (a *consoleAPI) said(r *http.Request) (any, error) {
	paths, err := a.db.RoleTranscripts(r.PathValue("id"), "orchestrator")
	if err != nil {
		return nil, err
	}
	return conversation.ReadSaid(r.Context(), paths)
}

// tellTask puts words to the orchestrator of a Task, from no conversation.
func (a *consoleAPI) tellTask(r *http.Request) (any, error) {
	var b struct{ Text string }
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.Text) == "" {
		return nil, &apiError{400, lang.Errorf("보낼 말을 적어 주세요")}
	}
	_, err := a.db.Tell(r.PathValue("id"), b.Text)
	return okResult(clientError(err))
}

type datedFile struct {
	snapshot.FileCount
	At string `json:"at"`
}

func (a *consoleAPI) diff(r *http.Request) (any, error) {
	query := r.URL.Query()
	task, piece := r.PathValue("id"), query.Get("piece")
	if query.Has("review") {
		return a.look(a.reviewDiff)(r)
	}
	if query.Has("piece") && piece == "" {
		return nil, &apiError{404, lang.Errorf("없는 조각")}
	}
	span, err := a.db.DiffRange(task, piece)
	if err != nil {
		return nil, err
	}
	file := query.Get("file")
	if file != "" && (!filepath.IsLocal(file) || file == "." || filepath.ToSlash(filepath.Clean(file)) != file) {
		return nil, &apiError{400, lang.Errorf("올바르지 않은 파일 경로")}
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(span.RunDir)), "internal.git")
	var result snapshot.Comparison
	if span.Base != "" && span.End != "" {
		result, err = snapshot.Compare(r.Context(), dir, span.Base, span.End, file)
		if err != nil {
			return nil, err
		}
	}
	out := map[string]any{"base": span.Base, "end": span.End}
	if file != "" {
		out["patch"], out["truncated"] = result.Patch, result.Truncated
		return out, nil
	}
	out["files"], err = a.datedFiles(r.Context(), task, piece, dir, span, result.Files)
	return out, err
}

func (a *consoleAPI) datedFiles(ctx context.Context, task, piece, dir string, span store.DiffRange, counts []snapshot.FileCount) ([]datedFile, error) {
	files := make([]datedFile, len(counts))
	if len(files) == 0 {
		return files, nil
	}
	times, err := a.fileTimes(ctx, task, piece, dir, span, counts)
	if err != nil {
		return nil, err
	}
	for i, f := range counts {
		at, ok := times[f.Path]
		if !ok {
			at = span.At
		}
		files[i] = datedFile{f, at}
	}
	return files, nil
}

func (a *consoleAPI) fileTimes(ctx context.Context, task, piece, dir string, overall store.DiffRange, counts []snapshot.FileCount) (map[string]string, error) {
	spans, err := a.db.PieceSpans(task, piece, overall.Through)
	if err != nil {
		return nil, err
	}
	changed := map[string]time.Time{}
	for _, p := range spans {
		for _, path := range p.Transcripts {
			if err := session.ReadChangeTimes(ctx, path, changed); err != nil {
				return nil, err
			}
		}
	}
	paths, err := piecePaths(ctx, dir, overall, spans, counts)
	if err != nil {
		return nil, err
	}
	times := map[string]string{}
	for i, p := range spans {
		start, err := time.Parse(time.RFC3339, p.StartAt)
		if err != nil {
			return nil, err
		}
		for _, path := range paths[i] {
			at := p.At
			// Concurrent pieces share a workspace. A change in this span may
			// have been written by another implementer's edit.
			if t, ok := changed[fileio.NormalizedPath(path)]; ok && t.IsZero() {
				at = ""
			} else if !t.Before(start) {
				at = t.Format(time.RFC3339Nano)
			}
			times[path] = at
		}
	}
	return times, nil
}

func piecePaths(ctx context.Context, dir string, overall store.DiffRange, spans []store.PieceSpan, counts []snapshot.FileCount) ([][]string, error) {
	if len(spans) == 1 && spans[0].Base == overall.Base && spans[0].End == overall.End {
		names := make([]string, len(counts))
		for i, f := range counts {
			names[i] = f.Path
		}
		return [][]string{names}, nil
	}
	ranges := make([]snapshot.Range, len(spans))
	for i, p := range spans {
		ranges[i] = snapshot.Range{From: p.Base, To: p.End}
	}
	return snapshot.ChangedPaths(ctx, dir, ranges)
}

func (a *consoleAPI) reviewDiff(r *http.Request) (any, error) {
	view, err := taskloop.ReviewDiff(r.Context(), a.db, r.PathValue("id"))
	if err != nil {
		return controlled(err)
	}
	return view, nil
}
