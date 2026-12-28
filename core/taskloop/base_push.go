package taskloop

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type BasePush struct {
	Commit    string `json:"commit"`
	Untracked bool   `json:"untracked,omitempty"`
	Count     string `json:"count,omitempty"`
}

func (g Task) tracksBase(ctx context.Context) bool {
	_, err := userGit(ctx, g.Repo, nil, nil, "show-ref", "--verify", "--quiet", originRef+g.Base)
	return err == nil
}

func (g Task) fetchBaseIfMissing(ctx context.Context) error {
	if g.tracksBase(ctx) {
		return nil
	}
	return fetchBase(ctx, g.Repo, g.Base)
}

// PreviewBase uses only local refs. A tracking ref can outlive the branch.
func (g Task) PreviewBase(ctx context.Context, commit string) (*BasePush, error) {
	if origin, err := hasOrigin(ctx, g.Repo); err != nil || !origin {
		return nil, err
	}
	p := &BasePush{Commit: commit[:7], Untracked: !g.tracksBase(ctx)}
	if p.Untracked {
		if count, err := userValue(ctx, g.Repo, "rev-list", "--count", commit, "--not", "--remotes=origin"); err == nil {
			p.Count = count
		}
	}
	return p, nil
}

// EnsureBase creates only a missing branch, from the commit seen at registration.
func (g Task) EnsureBase(ctx context.Context, commit string) (*lang.Text, error) {
	if origin, err := hasOrigin(ctx, g.Repo); err != nil || !origin {
		return nil, err
	}
	address, _, err := gitops.PushAddress(ctx, g.Repo)
	if err != nil {
		return nil, err
	}
	ref := "refs/heads/" + g.Base
	exists := func() (bool, error) {
		row, err := userValue(ctx, g.Repo, "ls-remote", "--refs", "--exit-code", "--", address, ref)
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 2 {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if head, name, ok := strings.Cut(row, "\t"); !ok || head == "" || name != ref || strings.Contains(row, "\n") {
			return false, lang.Errorf("전송 브랜치의 현재 커밋을 확인할 수 없습니다")
		}
		return true, nil
	}
	found, err := exists()
	if err != nil {
		if g.fetchBaseIfMissing(ctx) == nil {
			return nil, nil
		}
		return nil, lang.Errorf("origin에서 %s 브랜치를 확인할 수 없어 Task를 등록할 수 없음: %w", g.Base, err)
	}
	var note *lang.Text
	if !found {
		var skipped []string
		push := gitops.Push{Address: address, Commit: commit, Branch: g.Base, Was: new("")}
		if local, err := userValue(ctx, g.Repo, "rev-parse", "--verify", ref); err != nil || local != commit {
			return nil, lang.Errorf("그사이 base 브랜치가 바뀜. 확인한 뒤 다시 등록")
		}
		if err := sendBase(gitops.NoteSkipped(ctx, &skipped), g.Repo, push); err == nil {
			note = lang.Textf("origin에 %s 브랜치가 없어 먼저 push했음 (커밋 %s)", g.Base, commit[:7])
		} else if now, _ := exists(); now {
			note = lang.Textf("push는 실패했지만 origin에 지금 %s 브랜치가 있음", g.Base)
		} else {
			return nil, lang.Errorf("origin에 %s 브랜치 push 실패: %w", g.Base, err)
		}
		if len(skipped) > 0 {
			note = lang.Textf("%s, 저장소 훅은 돌리지 않음(모델이 고치거나 정했을 수 있는 폴더 %s)", note, strings.Join(skipped, ", "))
		}
	}
	if err := g.fetchBaseIfMissing(ctx); err != nil {
		err = lang.Errorf("origin에서 %s 브랜치를 가져올 수 없어 Task를 등록할 수 없음. 먼저 push하거나 다른 브랜치를 고른다: %w", g.Base, err)
		if note != nil {
			err = lang.Errorf("%s\n%w", note, err)
		}
		return nil, err
	}
	return note, nil
}

func sendBase(ctx context.Context, repo string, push gitops.Push) error {
	cmd, err := push.Command(ctx, repo)
	if err != nil {
		return err
	}
	var diag bytes.Buffer
	cmd.Stderr = &diag
	out, err := cmd.Output()
	refused, records, targets := push.Answer(string(out))
	if err == nil && records == 1 && targets <= 1 && refused == "" {
		return nil
	}
	if said := push.Plain(string(out) + "\n" + diag.String()); said != "" {
		return errors.New(said)
	}
	if err != nil {
		return err
	}
	return lang.Errorf("전송 브랜치의 현재 커밋을 확인할 수 없습니다")
}

func RecordBasePush(db *store.Store, id string, note *lang.Text) error {
	if note == nil {
		return nil
	}
	return db.Decision(id, store.Decision{Kind: "decision", Actor: "harness", Situation: "Task 등록", Choice: note.Error(), RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)})
}
