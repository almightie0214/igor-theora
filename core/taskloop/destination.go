package taskloop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
)

func digest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
func (t targetBase) binding(branch string) store.Target {
	result := store.Target{Local: t.local, Ref: "refs/heads/" + branch, Expected: t.remote}
	if t.origin {
		result.AddressHash = digest(t.address)
	}
	return result
}

func (r *run) destination(ctx context.Context, expected string) (string, error) {
	address, _, err := gitops.PushAddress(ctx, r.task.Repo)
	if err != nil {
		return "", err
	}
	head, err := r.readRemote(ctx, address)
	if err != nil || head != expected {
		return "", lang.Errorf("전송 대상의 브랜치를 확인할 수 없거나 가져온 커밋과 다릅니다")
	}
	return address, nil
}

func masked(address string) string {
	if address == "" {
		return lang.Say("로컬만")
	}
	return gitops.ShownAddress(address)
}

func (r *run) readRemote(ctx context.Context, address string) (string, error) {
	ref := "refs/heads/" + r.task.Base
	row, err := userValue(ctx, r.task.Repo, "ls-remote", "--refs", "--exit-code", "--", address, ref)
	head, name, ok := strings.Cut(row, "\t")
	if err != nil || !ok || name != ref {
		return "", lang.Errorf("전송 브랜치의 현재 커밋을 확인할 수 없습니다")
	}
	return head, nil
}

// Recovery follows only the recorded push endpoint. A separate fetch URL
// can still point at the pre-push commit.
func (r *run) recoveryTarget(ctx context.Context) (targetBase, error) {
	var t targetBase
	repo := r.task.Repo
	target := r.landing.Target
	if target.Ref != "refs/heads/"+r.task.Base || r.landing.Commit == "" {
		return t, errDestination
	}
	local, err := userValue(ctx, repo, "rev-parse", "--verify", target.Ref)
	if err != nil {
		return t, err
	}
	t.local = local
	if target.AddressHash == "" {
		return t, nil
	}
	t.origin = true
	address, _, err := gitops.PushAddress(ctx, r.task.Repo)
	if err != nil {
		return t, err
	}
	if digest(address) != target.AddressHash {
		return t, errDestination
	}
	t.address = address
	t.remote, err = r.readRemote(ctx, address)
	if err != nil {
		return t, err
	}
	if t.remote != r.landing.Commit && t.remote != target.Expected {
		if _, err = userGit(ctx, repo, nil, nil, "fetch", "--no-write-fetch-head", "--no-tags", "--no-recurse-submodules", "--", address, t.remote); err != nil {
			return t, lang.Errorf("원격 반영 이력 확인 실패")
		}
	}
	return t, nil
}
