package gitops

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Push sends one commit to one branch of the place that origin stands for.
type Push struct {
	Address string // as PushAddress gives it
	Commit  string
	Branch  string
	// Was is the commit that the branch has to be at there, empty for one that has to be new. Without it Git sends only
	// what goes on from the branch.
	Was *string
	// Asked tells that a person asked for just this push, so that it runs every hook of the repository, as in their own
	// terminal.
	Asked bool
}

func (p Push) ref() string { return "refs/heads/" + p.Branch }

// Command gives Git a private remote for this one command with one explicit push URL. The address is a value of the
// settings, never a repository argument to git push. What Git knows of the branches of origin follows, as it does for a
// push to origin itself.
func (p Push) Command(ctx context.Context, repo string) (*exec.Cmd, error) {
	to, receive, err := PushTo(ctx, repo, p.Address)
	if err != nil {
		return nil, err
	}
	if to != p.Address {
		return nil, lang.Errorf("전송 주소가 가리키는 곳이 그사이 바뀌어 보내지 않습니다")
	}
	name := "theora-" + rand.Text()
	key := "remote." + name
	args := []string{"-c", key + ".url=" + to, "-c", key + ".pushurl=" + to, "-c", key + ".fetch=+refs/heads/*:refs/remotes/origin/*",
		"push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no"}
	if p.Was != nil {
		args = append(args, "--force-with-lease="+p.ref()+":"+*p.Was)
	}
	if receive != "" {
		args = append(args, receive)
	}
	if p.Asked { // They look on.
		args = append(args, "--progress")
	}
	return repositoryCommand(ctx, repo, p.Asked, append(args, "--", name, p.Commit+":"+p.ref())...)
}

// Answer reads what a push printed: how many branches and places it tells of, and why the branch was not taken, empty when
// it does not say that.
func (p Push) Answer(printed string) (refused string, records, targets int) {
	for line := range strings.SplitSeq(printed, "\n") {
		if strings.HasPrefix(line, "To ") {
			targets++
		}
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(fields) != 3 || len(fields[0]) != 1 {
			continue
		}
		records++
		refused = ""
		if fields[0] == "!" && strings.HasSuffix(fields[1], ":"+p.ref()) && (strings.HasPrefix(fields[2], "[rejected]") || strings.HasPrefix(fields[2], "[remote rejected]")) {
			refused = fields[2]
		}
	}
	return refused, records, targets
}

// Plain is what a push printed, as Git writes it for a person and without what logs in at the address.
func (p Push) Plain(printed string) string {
	return strings.TrimSpace(strings.NewReplacer(p.Address, ShownAddress(p.Address), p.Commit+":"+p.ref(), p.Branch, "\t", " ").Replace(printed))
}

// PushAddress gives the one address that a push to origin goes to, and how a person names that place.
func PushAddress(ctx context.Context, repo string) (address, place string, err error) {
	raw, err := output(ctx, repo, "remote", "get-url", "--push", "--all", "origin")
	address = strings.TrimSuffix(raw, "\n")
	if err != nil || address == "" || strings.ContainsAny(address, "\r\n") || strings.TrimSpace(address) != address {
		return "", "", lang.Errorf("origin 전송 주소가 정확히 하나여야 합니다")
	}
	place = Place(address)
	// A string accepted as a URL can still name another configured remote.
	names, err := output(ctx, repo, "remote")
	if err != nil {
		return "", "", lang.Errorf("원격 이름을 확인할 수 없습니다")
	}
	if slices.Contains(strings.Split(strings.TrimSpace(names), "\n"), address) {
		return "", "", lang.Errorf("전송 주소가 다른 원격 이름과 같습니다. 실제 주소를 지정하세요")
	}
	if !filepath.IsAbs(address) && !strings.Contains(address, ":") {
		address = filepath.Join(repo, address)
	}
	if address, _, err = PushTo(ctx, repo, address); err != nil {
		return "", "", err
	}
	return address, place, final(ctx, repo, address)
}

// OwnOrigin tells whether no model could have written the address that a checkout of a project reads origin from. A linked
// checkout has the settings of its project, where it is known also before a sandbox opened the checkout.
func OwnOrigin(ctx context.Context, repo, project string) (bool, error) {
	places, err := findPlaces(project)
	if err == nil {
		err = places.checkSettings(ctx)
	}
	if err != nil || places.theirs {
		return false, err
	}
	address, err := output(ctx, repo, "remote", "get-url", "origin")
	if err != nil || repo == project {
		return err == nil, err
	}
	of, err := output(ctx, project, "remote", "get-url", "origin")
	return address == of, err
}

// final refuses an address that Git would rewrite once more when it is told of it.
func final(ctx context.Context, repo, address string) error {
	rules, err := output(ctx, repo, "config", "-z", "--get-regexp", `^url\..*\.(pushinsteadof|insteadof)$`)
	if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) {
		return lang.Errorf("전송 주소 치환 설정 확인 실패")
	}
	for line := range strings.SplitSeq(rules, "\x00") {
		if _, prefix, ok := strings.Cut(line, "\n"); ok && strings.HasPrefix(address, prefix) {
			return lang.Errorf("전송 주소가 다시 치환됩니다")
		}
	}
	direct, err := output(ctx, repo, "ls-remote", "--get-url", "--", address)
	if err != nil || strings.TrimSpace(direct) != address {
		return lang.Errorf("전송 주소가 다시 치환됩니다")
	}
	return nil
}

// ShownAddress is an address without what logs in there.
func ShownAddress(address string) string {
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

// Place names an address as a person does: github.com/almond-lab/demo-kit, or the folder that it is.
func Place(address string) string {
	if filepath.IsAbs(address) {
		return address
	}
	place := ShownAddress(address)
	if _, rest, ok := strings.Cut(place, "://"); ok {
		place = rest
	} else if host, path, ok := strings.Cut(place, ":"); ok { // git@github.com:almond-lab/demo-kit.git
		place = host + "/" + strings.TrimPrefix(path, "/")
	}
	return strings.TrimSuffix(strings.TrimSuffix(place, "/"), ".git")
}

func output(ctx context.Context, repo string, args ...string) (string, error) {
	cmd, err := ProjectCommand(ctx, repo, args...)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = CommandError(args, err, exit.Stderr)
	}
	return string(out), err
}
