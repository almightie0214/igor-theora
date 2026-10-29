package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func (g *fakeGitBound) CherryPickWiki(ctx context.Context, head, commit string) (string, error) {
	err := g.begin(ctx, "CherryPickWiki", head, commit)
	g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	path, err := g.PrepareGoalDesign(ctx, head)
	if err != nil {
		return "", err
	}
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	right, ok := g.state.commits[commit]
	if !ok || len(right.parents) != 1 {
		return "", errors.New("unknown wiki commit or parent")
	}
	base, left := g.state.commits[right.parents[0]].files, g.state.commits[head].files
	files := fakeClone(left)
	var conflicts []string
	for _, name := range fakeChanges(base, right.files) {
		target := fakeWikiTarget(name, base, left)
		data, clean := fakeWikiLines(base[name], left[target], right.files[name])
		if !clean {
			conflicts = append(conflicts, target)
			continue
		}
		if data == nil {
			delete(files, target)
		} else {
			files[target] = data
		}
	}
	if len(conflicts) != 0 {
		slices.Sort(conflicts)
		return "", &gitops.ErrMergeConflict{Files: conflicts}
	}
	if err := fakeWriteTree(path, files); err != nil {
		return "", err
	}
	id := g.state.commit([]string{head}, files, right.message)
	g.state.setHead(path, id)
	return id, nil
}

// These fixtures use equal-length line edits and one unambiguous page rename.
func fakeWikiTarget(name string, base, left map[string][]byte) string {
	if _, exists := left[name]; exists || base[name] == nil {
		return name
	}
	before := strings.Split(string(base[name]), "\n")
	for target, data := range left {
		if _, existed := base[target]; existed {
			continue
		}
		after := strings.Split(string(data), "\n")
		if len(before) != len(after) {
			continue
		}
		equal := 0
		for i := range before {
			if before[i] == after[i] {
				equal++
			}
		}
		if equal*2 > len(before) {
			return target
		}
	}
	return name
}

func fakeWikiLines(base, left, right []byte) ([]byte, bool) {
	switch {
	case bytes.Equal(left, base), bytes.Equal(left, right):
		return bytes.Clone(right), true
	case bytes.Equal(right, base):
		return bytes.Clone(left), true
	case base == nil || left == nil || right == nil:
		return nil, false
	}
	b, l, r := strings.Split(string(base), "\n"), strings.Split(string(left), "\n"), strings.Split(string(right), "\n")
	if len(b) != len(l) || len(b) != len(r) {
		return nil, false
	}
	for i := range b {
		if l[i] != b[i] && r[i] != b[i] && l[i] != r[i] {
			return nil, false
		}
		if r[i] != b[i] {
			l[i] = r[i]
		}
	}
	return []byte(strings.Join(l, "\n")), true
}

func wikiPublishPage() string {
	var b strings.Builder
	b.WriteString("---\ndescription: Topic\n---\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&b, "Knowledge line %02d.\n", i)
	}
	return b.String()
}

func wikiPublishEdit(body, who string, line int) string {
	return strings.Replace(body, fmt.Sprintf("Knowledge line %02d.", line), who+" changed this line.", 1)
}
