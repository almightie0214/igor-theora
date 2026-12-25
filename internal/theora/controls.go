package theora

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func controlCommand(args []string) bool {
	if len(args) < 3 || !validTaskNumber(args[2]) {
		return false
	}
	switch args[1] {
	case "confirm-unpushed":
		return len(args) == 5
	case "diff":
		return len(args) == 3
	case "apply", "discard":
		return len(args) == 4 && args[3] != ""
	case "limits":
		return len(args) >= 5 && len(args)%2 == 1
	}
	return false
}
func controlCLI(ctx context.Context, args []string, home, profile string, db *store.Store, client *http.Client, out io.Writer) error {
	id := args[2]
	switch args[1] {
	case "confirm-unpushed":
		return taskloop.ConfirmUnpushed(ctx, db, home, id, args[3], args[4])
	case "diff":
		view, err := taskloop.ReviewDiff(ctx, db, id)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(view)
	case "discard":
		return taskloop.Discard(ctx, db, id, args[3])
	case "limits":
		raw, err := limitFlags(args[3:])
		if err != nil {
			return err
		}
		return taskloop.ChangeLimits(ctx, db, home, id, raw)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return taskloop.Run(ctx, id, taskloop.Options{Home: home, Profile: profile, WorkerExe: filepath.Join(filepath.Dir(exe), workerName), Store: db, Client: client, Progress: out, Approval: args[3]})
}
func limitFlags(args []string) (json.RawMessage, error) {
	fields := map[string]any{}
	for i := 0; i < len(args); i += 2 {
		key := strings.ReplaceAll(strings.TrimPrefix(args[i], "--"), "-", "_")
		switch key {
		case "max_cost_usd":
			fields[key] = args[i+1]
		case "max_tokens", "max_seconds":
			n, e := strconv.ParseInt(args[i+1], 10, 64)
			if e != nil {
				return nil, lang.Errorf("토큰과 초는 정수로 입력하세요")
			}
			fields[key] = n
		default:
			return nil, lang.Errorf("알 수 없는 상한: %s", args[i])
		}
	}
	return json.Marshal(fields)
}
func (a *consoleAPI) controlRoutes(mux *http.ServeMux) {
	for _, action := range []string{"apply", "discard", "limits"} {
		mux.HandleFunc("POST /api/tasks/{id}/"+action, a.jsonHandler(a.whenReady(a.look(func(r *http.Request) (any, error) {
			return a.control(r, action)
		}))))
	}
}
func (a *consoleAPI) control(r *http.Request, action string) (any, error) {
	id := r.PathValue("id")
	if action == "limits" {
		var raw json.RawMessage
		if err := decode(r, &raw, 4096); err != nil {
			return nil, err
		}
		return controlled(taskloop.ChangeLimits(r.Context(), a.db, a.home, id, raw))
	}
	var body struct {
		ID string `json:"review_id"`
	}
	if err := decode(r, &body, 4096); err != nil {
		return nil, err
	}
	if body.ID == "" {
		return nil, &apiError{400, lang.Errorf("검토 번호가 필요합니다")}
	}
	if action == "discard" {
		return controlled(taskloop.Discard(r.Context(), a.db, id, body.ID))
	}
	opts := taskloop.Options{Approval: body.ID, Home: a.home, Profile: a.profile, Store: a.db, WorkerExe: filepath.Join(filepath.Dir(a.executable), workerName), Client: a.providerClient, Progress: io.Discard}
	return controlled(taskloop.Run(r.Context(), id, opts))
}
func controlled(err error) (any, error) {
	if errors.Is(err, store.ErrTaskMissing) {
		return nil, &apiError{404, err}
	}
	if errors.Is(err, taskloop.ErrLimitInput) {
		return nil, &apiError{400, err}
	}
	if err != nil {
		return nil, &apiError{409, err}
	}
	return okResult(nil)
}
