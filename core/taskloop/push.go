package taskloop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// pushOnce sends the commit as the person's own Git would.
func (r *run) pushOnce(ctx context.Context, t targetBase) (sent, rejected bool) {
	push := gitops.Push{Address: t.address, Commit: r.landing.Commit, Branch: r.task.Base, Was: &t.remote}
	cmd, err := push.Command(ctx, r.task.Repo)
	if err != nil {
		return false, true
	}
	// Keep diagnostics in memory only. Trace records can contain credentials.
	var diag bytes.Buffer
	cmd.Stderr = &diag
	cmd.Env = append(cmd.Env, "GIT_TRACE2_EVENT=1", "GIT_TRACE_PACKET=1")
	out, err := cmd.Output()
	if cmd.Process == nil {
		return false, true
	}
	refused, records, targets := push.Answer(string(out))
	switch {
	case records > 1 || targets > 1:
		return false, false
	case err == nil:
		return records == 1 && refused == "", false
	case records == 1:
		return false, refused != ""
	}
	return false, beforeUpdate(diag.String(), push.Commit)
}

// A transport error alone never proves rejection once an update was sent.
func beforeUpdate(log, commit string) bool {
	var root string
	hook := -1
	var refused bool
	for line := range strings.SplitSeq(log, "\n") {
		if strings.Contains(line, "packet:") && strings.Contains(line, commit) {
			return false
		}
		var event struct {
			Event, Sid string
			Child      int    `json:"child_id"`
			Hook       string `json:"hook_name"`
			Code       int
		}
		if json.Unmarshal([]byte(line), &event) == nil {
			if event.Event == "start" && root == "" {
				root = event.Sid
			}
			if event.Sid != root {
				continue
			}
			if event.Event == "child_start" && event.Hook == "pre-push" {
				hook = event.Child
			}
			if event.Event == "child_exit" && event.Code != 0 && event.Child == hook {
				refused = true
			}
		}
		if connectionRefused(line) {
			refused = true
		}
	}
	return refused
}
func connectionRefused(line string) bool {
	for _, prefix := range []string{"fatal: Authentication failed", "fatal: could not read Username", "fatal: could not read Password", "ssh: Could not resolve hostname", "fatal: unable to connect to "} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return strings.HasPrefix(line, "fatal: unable to access ") && (strings.Contains(line, "Could not resolve host") || strings.Contains(line, "Failed to connect"))
}

// An unchanged remote tip alone cannot rule out a successful push and rewind.
// Require explicit confirmation of the server logs and bind it to both OIDs.
func ConfirmUnpushed(ctx context.Context, db *store.Store, home, id, commit, remote string) (err error) {
	release, err := db.StartTask(id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	state, err := db.TaskRun(id)
	if err != nil {
		return err
	}
	if state == nil || !state.Pending {
		return lang.Errorf("미확정 전송이 없습니다")
	}
	r := run{opts: Options{Home: home, Store: db}, task: Task{ID: id}, dir: state.Dir}
	if err = r.task.restoreSpec(state.Spec); err != nil {
		return err
	}
	unlock, err := r.lockProjectFile(ctx, "landing.lock")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	history, err := db.History(id)
	if err != nil {
		return err
	}
	r.round = history.Round
	r.landing, err = db.Landing(id, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round)
	if err != nil {
		return err
	}
	if r.landing.Push != "sending" || r.landing.Commit != commit {
		return lang.Errorf("미확정 전송 커밋이 일치하지 않습니다")
	}
	return r.confirmRemote(ctx, remote, state)
}

func (r *run) confirmRemote(ctx context.Context, remote string, state *store.TaskRun) error {
	t, err := r.recoveryTarget(ctx)
	if err != nil {
		return err
	}
	if !t.origin || t.remote != remote {
		return lang.Errorf("확인한 원격 커밋이 변경되었습니다")
	}
	for _, head := range []string{t.local, t.remote} {
		included, e := userAncestor(ctx, r.task.Repo, r.landing.Commit, head)
		if e != nil {
			return e
		}
		if included {
			return lang.Errorf("이미 반영된 커밋입니다. 실행 명령으로 복구하세요")
		}
	}
	// With the landing settled the console would lock the Task to record this, just when the person archives it or runs it again.
	if err := recordDeath(r.opts.Store, r.task.ID, state); err != nil {
		return err
	}
	r.landing.Push = "rejected"
	r.landing.Worktree = lang.Say("미갱신")
	d := r.newDecision("decision", "user", lang.Say("전송 기록 대조"), lang.Say("미반영 확인"), r.landing.Commit+" / "+remote)
	return r.opts.Store.SaveLanding(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round, r.landing, new(store.Decision(d)))
}
