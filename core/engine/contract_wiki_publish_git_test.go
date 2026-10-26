package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func contractWikiPick(c *gitContract, mode string) []any {
	seedTree := c.tree("seed", c.base)
	original := wikiPublishPage()
	c.write(seedTree, "docs/wiki/index.md", wikiIndex)
	c.write(seedTree, "docs/wiki/topic.md", original)
	base := c.capture(seedTree)
	wiki := filepath.Join(c.dir, ".theora", "worktrees", "wiki")
	c.must(c.git.AddWorktree(c.ctx, wiki, "", base))
	c.write(wiki, "docs/wiki/topic.md", wikiPublishEdit(original, "Librarian", 0))
	commit, err := c.git.CommitWiki(c.ctx, wiki, base, 1, []string{"g1"})
	c.must(err)
	mainTree := c.tree("human", base)
	target, humanLine := "docs/wiki/topic.md", 15
	if strings.HasPrefix(mode, "rename") {
		target = "docs/wiki/human/topic.md"
		c.must(os.Remove(filepath.Join(mainTree, "docs/wiki/topic.md")))
	}
	if strings.HasSuffix(mode, "conflict") {
		humanLine = 0
	}
	c.write(mainTree, target, wikiPublishEdit(original, "Human", humanLine))
	head := c.capture(mainTree)
	next, pickErr := c.git.CherryPickWiki(c.ctx, head, commit)
	var conflict *gitops.ErrMergeConflict
	if errors.As(pickErr, &conflict) {
		integration := filepath.Join(c.dir, ".theora", "worktrees", "integration")
		return []any{"conflict", strings.Join(conflict.Files, ","), c.at(head, target), c.treeHead(integration) == head, !c.dirty(integration), c.head(c.git) == c.base}
	}
	c.must(pickErr)
	goals, last, err := c.git.WikiHistory(c.ctx, next)
	c.must(err)
	return []any{"clean", target, c.at(next, target), slices.Equal(c.parents(next), []string{head}), goals["g1"] && last == base, c.head(c.git) == c.base}
}
