package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func contractMarkers(c *gitContract) []any {
	path, _, left, right := c.fork(true)
	files, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	body := c.disk(path, "base.txt")
	opening := strings.Index(body, "<<<<<<< HEAD\n")
	ours := strings.Index(body, "left\n")
	middle := strings.Index(body, "=======\n")
	theirs := strings.Index(body, "right\n")
	closing := strings.Index(body, ">>>>>>> "+right+"\n")
	return []any{strings.Join(files, ","), opening == 0, opening < ours && ours < middle,
		middle < theirs && theirs < closing, closing >= 0, c.treeHead(path) == left && c.git.PendingMerge(c.ctx, path)}
}

const contractBudgetLeft = `{"core_lines":10,"core_package_lines":30,"cmd_theora_lines":10,"core_packages":30,"sqlite_tables":10}`
const contractBudgetRight = `{"sqlite_tables":30,"core_packages":10,"cmd_theora_lines":30,"core_package_lines":10,"core_lines":30}`

func contractBudget(c *gitContract, invalid bool) []any {
	path, other := c.tree("left", c.base), c.tree("right", c.base)
	leftBody := contractBudgetLeft
	if invalid {
		leftBody = strings.Replace(leftBody, `"core_lines":10`, `"core_lines":null`, 1)
	}
	c.write(path, "theora.budget.json", leftBody+"\n")
	c.write(path, "base.txt", "left\n")
	left := c.capture(path)
	c.write(other, "theora.budget.json", contractBudgetRight+"\n")
	c.write(other, "base.txt", "right\n")
	right := c.capture(other)
	files, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	before, otherBefore := c.disk(path, "theora.budget.json"), c.disk(path, "base.txt")
	resolved, err := c.git.ResolveBudgetConflict(c.ctx, path)
	c.must(err)
	after := c.disk(path, "theora.budget.json")
	otherAfter := c.disk(path, "base.txt")
	validContent := after == before
	if !invalid {
		var values map[string]int
		c.must(json.Unmarshal([]byte(after), &values))
		validContent = len(values) == 5
		for _, value := range values {
			validContent = validContent && value == 30
		}
	}
	listed, err := c.git.ConflictFiles(c.ctx, path)
	c.must(err)
	pending, unchangedHead := c.git.PendingMerge(c.ctx, path), c.treeHead(path) == left
	again, err := c.git.ResolveBudgetConflict(c.ctx, path)
	c.must(err)
	c.must(c.git.AbortMerge(c.ctx, path))
	return []any{strings.Join(files, ","), resolved, validContent, strings.Join(listed, ","), pending,
		unchangedHead, c.disk(path, "base.txt") == "left\n", again,
		otherBefore == otherAfter && otherAfter == "<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> "+right+"\n", c.disk(path, "theora.budget.json") == leftBody+"\n"}
}

func contractSalvage(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "base.txt", "committed\n")
	head := c.capture(path)
	patch := filepath.Join(c.dir, ".theora", "patches", "changes.patch")
	n, err := c.git.Salvage(c.ctx, path, c.base, patch)
	c.must(err)
	first, err := os.ReadFile(patch)
	c.must(err)
	firstOK := n > 0 && n == len(first) && strings.Contains(string(first), "committed")
	c.must(os.Remove(filepath.Join(path, "base.txt")))
	c.write(path, "new.txt", "dirty addition\n")
	n, err = c.git.Salvage(c.ctx, path, c.base, patch)
	c.must(err)
	dirty, err := os.ReadFile(patch)
	c.must(err)
	info, err := os.Stat(patch)
	c.must(err)
	dirtyOK := strings.Contains(string(dirty), "base.txt") && strings.Contains(string(dirty), "new.txt") && strings.Contains(string(dirty), "dirty addition")
	unchanged := c.treeHead(path) == head && c.dirty(path)
	c.write(path, "base.txt", "committed\n")
	c.must(os.Remove(filepath.Join(path, "new.txt")))
	zero, err := c.git.Salvage(c.ctx, path, head, patch)
	c.must(err)
	empty, err := os.ReadFile(patch)
	c.must(err)
	return []any{firstOK, n > 0, int64(n) == info.Size(), dirtyOK, unchanged, zero == 0 && len(empty) == 0}
}

// Git operations use their normal clock. Rewrite only the fixture commit's dates
// afterwards so log ordering has distinct, deterministic seconds on real Git.
func (c *gitContract) stampHead(path string, order int) string {
	if _, ok := c.git.(*fakeGit); !ok {
		date := fmt.Sprintf("%d +0000", 1000000000+order)
		c.commandEnv([]string{"GIT_COMMITTER_DATE=" + date}, "-C", path, "commit", "--amend", "--no-edit", "--date="+date)
	}
	return c.treeHead(path)
}
func (c *gitContract) historyCapture(path, summary string, order int) string {
	_, err := c.git.Capture(c.ctx, path, gitops.Message{Summary: summary, Task: "g/task", Attempt: 1, Round: 1})
	c.must(err)
	return c.stampHead(path, order)
}
func (c *gitContract) logMessages(from, to string) ([]string, bool) {
	lines, err := c.git.UpstreamLog(c.ctx, from, to)
	c.must(err)
	var messages []string
	validIDs := true
	for _, line := range lines {
		id, message, ok := strings.Cut(line, " ")
		data, err := hex.DecodeString(id)
		validIDs = validIDs && ok && err == nil && len(id) == 12 && len(data) == 6
		messages = append(messages, message)
	}
	return messages, validIDs
}
func contractLog(c *gitContract) []any {
	path, other := c.tree("left", c.base), c.tree("right", c.base)
	c.write(path, "left.txt", "left\n")
	left := c.historyCapture(path, "Left change\nignored summary line", 1)
	c.write(other, "right.txt", "right\n")
	right := c.historyCapture(other, "Right change", 2)
	integration := c.integration(left)
	merged, err := c.git.Merge(c.ctx, integration, left, right)
	c.must(err)
	// Merge has already checked out this non-ff result.
	if c.treeHead(integration) != merged {
		c.t.Fatal("merge did not move integration head")
	}
	merged = c.stampHead(integration, 3)
	all, valid := c.logMessages(c.base, merged)
	fromLeft, validLeft := c.logMessages(left, merged)
	none, err := c.git.UpstreamLog(c.ctx, merged, merged)
	c.must(err)
	return []any{all, fromLeft, valid && validLeft, none == nil}
}

// This scenario tests log truncation, not Capture. Build the long history
// directly to avoid hundreds of unrelated worktree/index Git operations.
func contractLogLimit(c *gitContract) []any {
	head := c.base
	tree := ""
	if _, ok := c.git.(*fakeGit); !ok {
		tree = c.command("rev-parse", c.base+"^{tree}")
	}
	for i := 0; i < 51; i++ {
		message := fmt.Sprintf("History %02d", i)
		if g, ok := c.git.(*fakeGit); ok {
			g.state.mu.Lock()
			head = g.state.commit([]string{head}, g.state.commits[head].files, message)
			g.state.mu.Unlock()
		} else {
			date := fmt.Sprintf("%d +0000", 1000000000+i)
			head = c.commandEnv([]string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, "commit-tree", tree, "-p", head, "-m", message)
		}
		c.checkID(head)
	}
	messages, valid := c.logMessages(c.base, head)
	if len(messages) != 50 {
		c.t.Fatalf("log length = %d, want 50", len(messages))
	}
	return []any{len(messages), messages[0], messages[49], valid}
}

func contractDesign(c *gitContract) []any {
	path, err := c.git.PrepareGoalDesign(c.ctx, c.base)
	c.must(err)
	initial := c.treeHead(path) == c.base && c.disk(path, "base.txt") == "base\n"
	registered, ok, err := c.git.RegisteredBranch(c.ctx, path)
	c.must(err)
	detached := ok && registered == ""
	body := "Design A\r\nSecond line\r\n"
	first, err := c.git.CommitGoalDesign(c.ctx, path, "g", body)
	c.must(err)
	first = c.stampHead(path, 1)
	hash, err := c.git.LatestDesignHash(c.ctx, "g", first)
	c.must(err)
	hashOK := hash == fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	content := c.at(first, "docs/design/g.md") == "Design A\nSecond line\n" && c.disk(path, "docs/design/g.md") == "Design A\nSecond line\n"
	parent := slices.Equal(c.parents(first), []string{c.base})
	messages, valid := c.logMessages(c.base, first)
	subject := valid && slices.Equal(messages, []string{"Design g"})
	c.write(path, "stale.txt", "must be removed\n")
	rebuilt, err := c.git.PrepareGoalDesign(c.ctx, first)
	c.must(err)
	_, missing := os.Stat(filepath.Join(rebuilt, "stale.txt"))
	reset := rebuilt == path && c.treeHead(path) == first && os.IsNotExist(missing) && c.disk(path, "docs/design/g.md") == "Design A\nSecond line\n"
	second, err := c.git.CommitGoalDesign(c.ctx, path, "g", "Design B\n")
	c.must(err)
	second = c.stampHead(path, 2)
	newer, err := c.git.LatestDesignHash(c.ctx, "g", second)
	c.must(err)
	latest := newer == fmt.Sprintf("%x", sha256.Sum256([]byte("Design B\n"))) && slices.Equal(c.parents(second), []string{first})
	task := c.tree("task", second)
	c.write(task, "docs/design/g.md", "task edit\n")
	edit := c.historyCapture(task, "Design g-extra", 3)
	afterEdit, err := c.git.LatestDesignHash(c.ctx, "g", edit)
	c.must(err)
	retained := afterEdit == newer
	c.write(task, "no-hash.txt", "newest exact subject without hash\n")
	noHash := c.historyCapture(task, "Design g", 4)
	empty, err := c.git.LatestDesignHash(c.ctx, "g", noHash)
	c.must(err)
	absent, err := c.git.LatestDesignHash(c.ctx, "absent", noHash)
	c.must(err)
	return []any{initial, detached, hashOK, content, parent, subject, reset, latest, retained,
		empty == "", absent == "", c.head(c.git) == c.base && c.treeHead(path) == second}
}
func contractDesignInvalid(c *gitContract) []any {
	path, err := c.git.PrepareGoalDesign(c.ctx, c.base)
	c.must(err)
	invalid := []string{"", "-g", ".", "..", "a/b", "a\\b", "a b", "a\tb", "a\rb", "a\nb"}
	rejected := true
	for _, goal := range invalid {
		_, err := c.git.CommitGoalDesign(c.ctx, path, goal, "invalid\n")
		rejected = rejected && err != nil
		_, err = c.git.LatestDesignHash(c.ctx, goal, c.base)
		rejected = rejected && err != nil
	}
	task := c.tree("task", c.base)
	_, err = c.git.CommitGoalDesign(c.ctx, task, "g", "invalid location\n")
	_, absent := os.Stat(filepath.Join(path, "docs/design/g.md"))
	locationRejected := err != nil
	unchanged := c.treeHead(path) == c.base && c.head(c.git) == c.base && os.IsNotExist(absent)
	_, err = c.git.PrepareGoalDesign(c.ctx, strings.Repeat("a", 40))
	return []any{rejected && err != nil, locationRejected, unchanged}
}

func contractTaskForward(c *gitContract) []any {
	path, other := c.tree("task", c.base), c.tree("other", c.base)
	branch := "theora/g/task/a1"
	bound, err := c.git.Bind(c.ctx, branch)
	c.must(err)
	c.write(other, "base.txt", "forward\n")
	next := c.capture(other)
	c.must(bound.FastForwardTask(c.ctx, path, next, c.base))
	moved := c.treeHead(path) == next && c.head(bound) == next && c.disk(path, "base.txt") == "forward\n"
	c.must(bound.FastForwardTask(c.ctx, path, next, c.base))
	repeated := c.treeHead(path) == next && c.disk(path, "base.txt") == "forward\n"
	c.write(path, "base.txt", "dirty at target\n")
	c.must(bound.FastForwardTask(c.ctx, path, next, c.base))
	dirtyTarget := c.disk(path, "base.txt") == "dirty at target\n" && c.dirty(path)
	descendant := c.capture(path)
	c.write(path, "base.txt", "dirty descendant\n")
	c.must(bound.FastForwardTask(c.ctx, path, next, c.base))
	descendantHead := c.treeHead(path) == descendant && c.head(bound) == descendant
	descendantDisk := c.disk(path, "base.txt") == "dirty descendant\n" && c.dirty(path)
	unrelatedPath := c.tree("unrelated", c.base)
	c.write(unrelatedPath, "base.txt", "unrelated\n")
	unrelated := c.capture(unrelatedPath)
	err = bound.FastForwardTask(c.ctx, path, unrelated, c.base)
	refused := err != nil
	headIntact := c.treeHead(path) == descendant && c.head(bound) == descendant
	diskIntact := c.disk(path, "base.txt") == "dirty descendant\n"
	strictErr := bound.FastForwardCheckout(c.ctx, path, next, c.base)
	return []any{moved, repeated, dirtyTarget, descendantHead, descendantDisk, refused, headIntact, diskIntact,
		strictErr != nil && c.treeHead(path) == descendant, c.head(c.git) == c.base}
}

func TestFakeGitBudgetValidation(t *testing.T) {
	t.Parallel()
	cases := []string{
		`[]`, `null`, `{}`, contractBudgetLeft + ` {}`,
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"extra":10`, 1),
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"core_lines":10,"core_lines":20`, 1),
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"core_lines":0`, 1),
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"core_lines":-1`, 1),
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"core_lines":1.5`, 1),
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"core_lines":"10"`, 1),
		strings.Replace(contractBudgetLeft, `"core_lines":10`, `"core_lines":null`, 1),
	}
	for _, body := range cases {
		if _, _, err := fakeParseBudget([]byte(body)); err == nil {
			t.Errorf("accepted invalid budget %s", body)
		}
	}
	keys, values, err := fakeParseBudget([]byte(contractBudgetLeft))
	if err != nil || len(values) != 5 || !slices.Equal(keys, []string{"core_lines", "core_package_lines", "cmd_theora_lines", "core_packages", "sqlite_tables"}) {
		t.Fatalf("valid budget: %v %v %v", keys, values, err)
	}
}
