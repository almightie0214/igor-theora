package taskloop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) gateDeps(label string, at stage) gate.Deps {
	return gate.Deps{
		Repo: r.store, Workspace: filepath.Dir(r.work), RunDir: r.dir, Stall: r.opts.stall,
		Start: r.startWorker, Session: r.gateSession, Network: r.networkFacts,
		EnterCheck: func(command string) func() { return r.enterStage(at, 0, command) },
		RecordCheck: func(c gate.CheckResult) error {
			stage := label + " · " + store.StateText(c.Stage)
			if err := r.event("", "harness", "check", fmt.Sprintf("%s: %s (%s)", stage, c.Command, sandbox.Outcome(c.Exit, c.Stopped)), c.Output); err != nil {
				return err
			}
			return r.stalled(lang.Say("%s 검사", stage), c.Command, c.Stopped)
		},
	}
}

func (r *run) prepareWorkspace() error {
	if len(r.definition.Prepare) == 0 {
		return nil
	}
	defer r.enterStage(atWorkspace, 0, "")()
	state := filepath.Join(r.cache, "prepare-state")
	w, err := r.workerWithDeny(r.ctx, r.work, r.cache, state, false, nil)
	if err != nil {
		return err
	}
	d := r.gateDeps(atWorkspace.label.Error(), atWorkspace)
	err = d.PrepareWorkspace(r.ctx, w, r.cache, r.definition)
	if err = errors.Join(err, w.Close(), fileio.RemoveAll(state)); err != nil {
		return err
	}
	// Keep ignored dependencies and the build cache, but never publish
	// setup edits or generated files as the implementer's changes.
	if err := r.store.Restore(r.ctx, r.current); err != nil {
		return err
	}
	r.preparation = lang.Say("\n\n# 작업 환경\n작업 시작 시 이 폴더에서 다음 준비 명령이 성공했습니다. 준비된 의존성과 캐시를 사용하세요.\n%s", strings.Join(r.definition.Prepare, "\n"))
	return nil
}

func (r *run) loadDefinition(ctx context.Context, parent string, conflict bool) (string, error) {
	cmd := r.git.command(ctx, r.exportDir(), "cat-file", gitops.BatchFormat)
	found, err := gitops.ReadObjects(cmd, func(asked []gitops.Object) (string, int) {
		if len(asked) != 0 {
			return "", 0
		}
		return parent + ":" + gate.Filename, -1
	})
	if err != nil {
		return "", err
	}
	entry := found[0]
	if entry.ID == "" {
		return "", lang.Errorf("base에 검사 정의가 없음")
	}
	if conflict {
		return "", nil
	}
	if !strings.HasPrefix(entry.Mode, "100") {
		return "", lang.Errorf("%s의 %s 파일은 일반 파일이어야 함", parent[:7], gate.Filename)
	}
	data := entry.Data
	r.definition, err = gate.ParseDefinition(parent[:7]+":"+gate.Filename, data)
	if err != nil {
		return "", lang.Errorf("검사 정의 형식 오류: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (r *run) verifyDefinition(ctx context.Context, digest string) (err error) {
	db := r.opts.Store
	repo := fileio.NormalizedPath(r.task.Repo)
	passed, err := db.GateDefinitionPassed(repo, digest)
	if err != nil || passed {
		return err
	}
	defer r.enterStage(atDefinition, 0, "")()
	release, err := r.lockProjectFile(ctx, "definition.lock")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	passed, err = db.GateDefinitionPassed(repo, digest)
	if err != nil || passed {
		return err
	}
	if err := gate.VerifyDefinition(ctx, r.base, r.definition, r.gateDeps(atDefinition.label.Error(), atDefinition)); err != nil {
		return err
	}
	situation, choice := store.GateDefinitionPass(lang.Current(), digest)
	return r.decide("decision", "harness", situation, choice, lang.Say("깨끗한 base 사본에서 준비 명령과 모든 검사를 통과함"))
}
