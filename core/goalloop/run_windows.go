// Package goalloop runs one Goal in a private working copy.
package goalloop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type Goal struct {
	ID, Repo, Base, Goal string
	Exclude              []string
	Wheels               int
}

// Load resolves relative repository paths against the human-authored Goal file.
func Load(path string) (Goal, error) {
	var g Goal
	f, err := os.Open(path)
	if err != nil {
		return g, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&g); err != nil {
		return g, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return g, errors.New("expected one Goal JSON object")
	}
	if err := g.validate(); err != nil {
		return g, err
	}
	if !filepath.IsAbs(g.Repo) {
		g.Repo = filepath.Join(filepath.Dir(path), g.Repo)
	}
	g.Repo, err = filepath.Abs(g.Repo)
	return g, err
}

var goalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (g Goal) validate() error {
	if !goalID.MatchString(g.ID) || strings.TrimSpace(g.Repo) == "" || strings.TrimSpace(g.Base) == "" || strings.TrimSpace(g.Goal) == "" || g.Wheels < 1 {
		return errors.New("Goal requires an alphanumeric id (hyphen and underscore allowed), repo, base, goal and positive wheels")
	}
	return nil
}

type Options struct {
	Home, WorkerExe       string
	Implementer, Reviewer implement.Provider
	Progress              io.Writer
	Stall                 time.Duration
	Compact               int
	StartWorker           func(context.Context, string, string, sandbox.Policy, sandbox.Env) (Worker, error)
}

type Result struct {
	Dir          string `json:"dir"`
	CleanupError string `json:"cleanup_error,omitempty"`
	Wheel        int    `json:"wheel"`
	Reason       string `json:"reason"`
	Detail       string `json:"detail,omitempty"`
	Branch       string `json:"branch,omitempty"`
	Commit       string `json:"commit,omitempty"`
}

type run struct {
	goal                           Goal
	opts                           Options
	dir, work, cache, project, ref string
	private                        []string
	git                            localGit
	store                          *snapshot.Repo
	definition                     gate.Definition
	localFiles                     []string
	parent, base, current          string
	agents, claude                 string
	sessionNumber                  int
	wheel                          int
	events                         *json.Encoder
	logErr                         error
}

func jsonFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, append(data, '\n'), 0600)
}

func (r *run) event(kind string, data any) error {
	if r.logErr == nil {
		r.logErr = r.events.Encode(map[string]any{"time": time.Now().UTC(), "wheel": r.wheel, "event": kind, "data": data})
	}
	return r.logErr
}

// Run returns a non-nil error for every human stop as well as operational
// failures. Once a run directory exists its path is returned even on failure.
func Run(ctx context.Context, goal Goal, opts Options) (result Result, err error) {
	r, err := newRun(goal, opts)
	if err != nil {
		return result, err
	}
	result.Dir = r.dir
	workspace := filepath.Dir(r.work)
	fmt.Fprintf(r.opts.Progress, "workspace %s\n", workspace)
	defer func() {
		result.Wheel = r.wheel
		if err != nil {
			result.Reason = cmp.Or(result.Reason, "error")
			result.Detail = err.Error()
		}
		if cleanupErr := os.RemoveAll(workspace); cleanupErr != nil {
			result.CleanupError = fmt.Sprintf("remove workspace %s: %v", workspace, cleanupErr)
			fmt.Fprintln(r.opts.Progress, result.CleanupError)
		}
		err = errors.Join(err, jsonFile(filepath.Join(r.dir, "result.json"), result))
		fmt.Fprintf(r.opts.Progress, "%s (%s)\n", result.Reason, r.dir)
	}()
	f, err := os.OpenFile(filepath.Join(r.dir, "events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	r.events = json.NewEncoder(f)
	if err := os.Mkdir(r.cache, 0700); err != nil {
		return result, err
	}
	if err := r.prepare(ctx); err != nil {
		if errors.Is(err, gate.ErrNoProgress) {
			result.Reason = "no_progress"
		}
		return result, err
	}
	return r.runWheels(ctx, result)
}

func newRun(goal Goal, opts Options) (*run, error) {
	if err := goal.validate(); err != nil {
		return nil, err
	}
	if opts.Implementer == nil || opts.Reviewer == nil || !filepath.IsAbs(opts.Home) {
		return nil, errors.New("provider and absolute Theora home are required")
	}
	repo, err := filepath.Abs(goal.Repo)
	if err != nil {
		return nil, err
	}
	goal.Repo = repo
	if opts.Progress == nil {
		opts.Progress = io.Discard
	}
	if opts.StartWorker == nil {
		opts.StartWorker = func(ctx context.Context, exe, dir string, p sandbox.Policy, env sandbox.Env) (Worker, error) {
			return sandbox.Start(ctx, exe, dir, p, env)
		}
	}
	private := []string{filepath.Join(opts.Home, "config"), filepath.Join(opts.Home, "data"), filepath.Join(opts.Home, "projects")}
	for _, dir := range private {
		if err := fileio.EnsurePrivateDirectory(dir); err != nil {
			return nil, err
		}
	}
	key, err := ProjectKey(repo)
	if err != nil {
		return nil, err
	}
	project, err := projectDir(opts.Home, key)
	if err != nil {
		return nil, err
	}
	runs := filepath.Join(project, "runs")
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	dir := filepath.Join(runs, goal.ID+"-"+stamp)
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	workspace, err := workspaceDir(opts.Home)
	if err != nil {
		return nil, errors.Join(err, os.Remove(dir))
	}
	return &run{
		goal: goal, opts: opts, private: private, project: project,
		ref: "refs/theora/" + goal.ID + "/" + stamp + "/snapshots",
		dir: dir, work: filepath.Join(workspace, "work"), cache: filepath.Join(workspace, "cache"),
	}, nil
}

func (r *run) runWheels(ctx context.Context, result Result) (Result, error) {
	var last handoff
	for r.wheel = 1; ; r.wheel++ {
		fmt.Fprintf(r.opts.Progress, "wheel %d/%d\n", r.wheel, r.goal.Wheels)
		if err := r.event("wheel_start", r.current); err != nil {
			return result, err
		}
		h, err := r.turn(ctx, last)
		if err != nil {
			h.Decision, h.Detail = "error", err.Error()
			if ctx.Err() != nil {
				h.Decision = "canceled"
			}
		} else if h.Decision == "retry" && r.wheel == r.goal.Wheels {
			h.Decision, h.Detail = "wheel_limit", fmt.Sprintf("wheel limit reached (%d)", r.goal.Wheels)
		}
		if saveErr := r.saveHandoff(h, ""); saveErr != nil {
			return result, errors.Join(err, saveErr)
		}
		if logErr := r.event("wheel_verdict", h); logErr != nil {
			return result, errors.Join(err, logErr)
		}
		fmt.Fprintf(r.opts.Progress, "wheel %d: %s\n", r.wheel, h.Decision)
		switch {
		case err != nil:
			result.Reason = h.Decision
			return result, err
		case h.Decision == "pass":
			oid, err := r.export(ctx)
			if err != nil {
				return result, err
			}
			result.Reason, result.Branch, result.Commit = "passed", "theora/"+r.goal.ID, oid
			return result, nil
		case h.Decision != "retry":
			result.Reason = h.Decision
			return result, errors.New(cmp.Or(h.Detail, h.Interpretation, h.Decision))
		}
		last = h
	}
}
