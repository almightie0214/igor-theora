package conversation

import (
	"context"
	"errors"
	"os/exec"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// Origin tells how the branch of a folder stands at origin, as far as this computer knows.
type Origin struct {
	Place  string // as a person names it, such as github.com/almond-lab/demo-kit; empty without an origin
	Branch string // the one in use here, empty for a commit of none
	Commit string // the last one of the branch there, empty where it has no such branch
}

func AtOrigin(ctx context.Context, folder string) (Origin, error) {
	index, err := indexOf(folder)
	if errors.Is(err, errNoRepository) {
		return Origin{}, nil
	}
	if err != nil {
		return Origin{}, err
	}
	address, err := readProjectGit(ctx, index.top, nil, "remote", "get-url", "origin")
	if _, none := errors.AsType[*exec.ExitError](err); none {
		return Origin{}, ctx.Err()
	}
	if err != nil {
		return Origin{}, err
	}
	o := Origin{Place: gitops.Place(strings.TrimSpace(string(address)))}
	refs, err := readProjectGit(ctx, index.top, nil, "for-each-ref", "--format=%(HEAD)%(refname) %(objectname)", "refs/heads", theirs)
	if err != nil {
		return o, err
	}
	known := map[string]string{}
	for line := range strings.Lines(string(refs)) {
		ref, commit, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name, ok := strings.CutPrefix(ref, "*refs/heads/"); ok {
			o.Branch = name
		} else if name, ok := strings.CutPrefix(ref, theirs); ok {
			known[name] = commit
		}
	}
	o.Commit = known[o.Branch]
	return o, nil
}
