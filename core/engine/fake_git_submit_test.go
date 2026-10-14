package engine

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
)

// SubmitTree observes content without creating commits or moving any branch.
// JSON map ordering gives stable content identity; Git's exact hash is not needed.
func (g *fakeGitBound) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	err := g.begin(ctx, "SubmitTree", path, base)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", nil, err
	}
	if _, err := g.state.tree(path); err != nil {
		return "", nil, err
	}
	before, ok := g.state.commits[base]
	if !ok {
		return "", nil, fmt.Errorf("unknown submit base %s", base)
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return "", nil, err
	}
	data, err := json.Marshal(files)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%x", sha1.Sum(data)), fakeChanges(before.files, files), nil
}
