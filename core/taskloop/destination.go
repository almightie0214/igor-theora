package taskloop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"net/url"
	"os/exec"
	"path/filepath"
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

func (r *run) pushAddress(ctx context.Context) (string, error) {
	repo := r.task.Repo
	raw, err := userGit(ctx, repo, nil, nil, "remote", "get-url", "--push", "--all", "origin")
	address := strings.TrimSuffix(string(raw), "\n")
	if err != nil || address == "" || strings.ContainsAny(address, "\r\n") || strings.TrimSpace(address) != address {
		return "", lang.Errorf("origin 전송 주소가 정확히 하나여야 합니다")
	}
	// A string accepted as a URL can still name another configured remote.
	names, e := userValue(ctx, repo, "remote")
	if e != nil {
		return "", lang.Errorf("원격 이름을 확인할 수 없습니다")
	}
	for name := range strings.SplitSeq(names, "\n") {
		if name == address {
			return "", lang.Errorf("전송 주소가 다른 원격 이름과 같습니다. 실제 주소를 지정하세요")
		}
	}
	if !filepath.IsAbs(address) && !strings.Contains(address, ":") {
		address = filepath.Join(repo, address)
	}
	if address, _, e = gitops.PushTo(ctx, repo, address); e != nil {
		return "", e
	}
	return verifyURL(ctx, repo, address)
}
func verifyURL(ctx context.Context, repo, address string) (string, error) {
	// A resolved URL passed as an argument must not be rewritten a second time.
	rules, e := userGit(ctx, repo, nil, nil, "config", "-z", "--get-regexp", `^url\..*\.(pushinsteadof|insteadof)$`)
	if exit, ok := errors.AsType[*exec.ExitError](e); e != nil && (!ok || exit.ExitCode() != 1) {
		return "", lang.Errorf("전송 주소 치환 설정 확인 실패")
	}
	for line := range strings.SplitSeq(string(rules), "\x00") {
		if _, prefix, ok := strings.Cut(line, "\n"); ok && strings.HasPrefix(address, prefix) {
			return "", lang.Errorf("전송 주소가 다시 치환됩니다")
		}
	}
	direct, e := userValue(ctx, repo, "ls-remote", "--get-url", "--", address)
	if e != nil || direct != address {
		return "", lang.Errorf("전송 주소가 다시 치환됩니다")
	}
	return address, nil
}
func (r *run) destination(ctx context.Context, expected string) (string, error) {
	address, err := r.pushAddress(ctx)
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
		return "로컬만"
	}
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
		return u.String()
	}
	if _, s, ok := strings.Cut(address, "@"); ok {
		address = s
	}
	s, _, _ := strings.Cut(address, "?")
	return s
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
	address, err := r.pushAddress(ctx)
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
