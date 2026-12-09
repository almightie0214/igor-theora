package taskloop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) gateDeps(checkLabel, stageName string) gate.Deps {
	return gate.Deps{
		Repo: r.store, Workspace: filepath.Dir(r.work), RunDir: r.dir, Stall: r.opts.stall,
		Start: r.startWorker, Session: r.gateSession, Network: r.networkFacts,
		EnterCheck: func(command string) func() { return r.enterStage(stageName, 0, command) },
		RecordCheck: func(c gate.CheckResult) error {
			stage := checkLabel + " · " + c.Stage
			r.mu.Lock()
			err := r.event("", "harness", "check", fmt.Sprintf("%s: %s (%s)", stage, c.Command, sandbox.Outcome(c.Exit, c.Stopped)), c.Output)
			r.mu.Unlock()
			if err != nil {
				return err
			}
			return r.stalled(stage+" 검사", c.Command, c.Stopped)
		},
	}
}

func (r *run) prepareDefinition(ctx context.Context) error {
	dir := r.exportDir()
	row, err := r.git.run(ctx, dir, nil, "ls-tree", r.parent, "--", gate.Filename)
	if err != nil {
		return err
	}
	if len(row) != 0 {
		return r.loadDefinition(ctx, string(row))
	}
	// Pin the pre-generation checkout too: the gate-init session can stop.
	if err := r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord(), nil); err != nil {
		return err
	}
	if r.previous != nil {
		id, err := r.git.value(ctx, dir, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		if id != r.parent {
			if err = r.adoptDefinition(ctx, id); err != nil {
				return err
			}
			return r.recordDefinition(ctx)
		}
	}
	def, err := gate.Generate(ctx, r.work, r.base, r.gateDeps("gate 정의 확인", "정의 확인"))
	if err != nil {
		return err
	}
	r.definition = def
	data, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		return err
	}
	if err = r.commitDefinition(ctx, append(data, '\n')); err != nil {
		return err
	}
	return r.recordDefinition(ctx)
}

func (r *run) recordDefinition(ctx context.Context) error {
	data, err := r.git.run(ctx, r.exportDir(), nil, "cat-file", "blob", r.parent+":"+gate.Filename)
	if err != nil {
		return err
	}
	r.definition, err = gate.ParseDefinition(r.parent[:7]+":"+gate.Filename, data)
	if err != nil {
		return err
	}
	d := r.newDecision("decision", "harness", "base에 gate 정의가 없음", "gate 정의 생성 "+r.parent+" "+strings.TrimSpace(string(data)), "정의의 형식·경로와 깨끗한 base의 prepare를 확인하고 고정함")
	if err = r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord(), new(store.Decision(d))); err != nil {
		return err
	}
	r.decisions = append(r.decisions, d)
	r.notifyDecision(d)
	return nil
}

func (r *run) commitDefinition(ctx context.Context, data []byte) error {
	dir := r.exportDir()
	if err := fileio.WriteFile(filepath.Join(dir, gate.Filename), data, 0600); err != nil {
		return err
	}
	if _, err := r.git.run(ctx, dir, nil, "add", "-f", "--", gate.Filename); err != nil {
		return err
	}
	if _, err := r.git.run(ctx, dir, nil, "commit", "-m", "Theora: gate 정의 생성"); err != nil {
		return err
	}
	head, err := r.git.value(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	return r.adoptDefinition(ctx, head)
}

func (r *run) adoptDefinition(ctx context.Context, parent string) error {
	dir := r.exportDir()
	if err := r.git.fetch(ctx, r.work, dir, parent); err != nil {
		return err
	}
	if _, err := r.git.run(ctx, r.work, nil, "checkout", "--force", "--detach", parent, "--"); err != nil {
		return err
	}
	root, err := os.OpenRoot(r.work)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err = r.checkoutPaths(root); err != nil {
		return err
	}
	r.localFiles = slices.DeleteFunc(r.localFiles, func(name string) bool { return fileio.NormalizedPath(name) == gate.Filename })
	r.store.SetExportBase(dir, r.localFiles)
	r.generated = true
	r.parent = parent
	r.base, err = r.store.Snapshot(ctx)
	r.current = r.base
	return err
}

func (r *run) loadDefinition(ctx context.Context, entry string) error {
	if !strings.HasPrefix(entry, "100") {
		return fmt.Errorf("%s:%s must be a regular file", r.parent[:7], gate.Filename)
	}
	data, err := r.git.run(ctx, r.exportDir(), nil, "cat-file", "blob", r.parent+":"+gate.Filename)
	if err != nil {
		return err
	}
	r.definition, err = gate.ParseDefinition(r.parent[:7]+":"+gate.Filename, data)
	if err != nil {
		return err
	}
	if r.previous != nil && len(r.previous.Checkout) > 0 {
		return nil
	}
	return r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord(), nil)
}
