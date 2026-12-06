package goalloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
)

func (r *run) gateDeps() gate.Deps {
	return gate.Deps{
		Repo: r.store, Workspace: filepath.Dir(r.work), RunDir: r.dir, Stall: r.opts.Stall,
		Start: r.startWorker, Session: r.gateSession,
		RecordCheck: func(c gate.CheckResult) error {
			return r.event("", "harness", "check", fmt.Sprintf("%s: %s (exit %d)", c.Stage, c.Command, c.Exit), c.Output)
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
		if !strings.HasPrefix(string(row), "100") {
			return fmt.Errorf("%s must be a regular file", gate.Filename)
		}
		data, err := r.git.run(ctx, dir, nil, "cat-file", "blob", r.parent+":"+gate.Filename)
		if err != nil {
			return err
		}
		r.definition, err = gate.ParseDefinition(data)
		return err
	}
	def, err := gate.Generate(ctx, r.work, r.base, r.gateDeps())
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
	return r.decide("harness", "base에 gate 정의가 없음", "gate 정의 생성 "+r.parent+" "+string(data), "깨끗한 base에서 prepare를 확인하고 고정함")
}

func (r *run) commitDefinition(ctx context.Context, data []byte) error {
	dir := r.exportDir()
	f, err := os.OpenFile(filepath.Join(dir, gate.Filename), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if _, err := r.git.run(ctx, dir, nil, "add", "-f", "--", gate.Filename); err != nil {
		return err
	}
	if _, err := r.git.run(ctx, dir, nil, "commit", "-m", "Theora: gate 정의 생성"); err != nil {
		return err
	}
	out, err := r.git.run(ctx, dir, nil, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	parent := strings.TrimSpace(string(out))
	if err := r.git.fetch(ctx, r.work, dir, parent); err != nil {
		return err
	}
	if _, err = r.git.run(ctx, r.work, nil, "checkout", "--force", "--detach", parent, "--"); err != nil {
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
	r.localFiles = slices.DeleteFunc(r.localFiles, func(name string) bool { return strings.EqualFold(name, gate.Filename) })
	r.store.SetExportBase(dir, r.localFiles)
	r.parent = parent
	r.base, err = r.store.Snapshot(ctx)
	r.current = r.base
	return err
}
