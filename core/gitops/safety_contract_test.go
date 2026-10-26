package gitops

import (
	"context"
	ast "go/ast"
	parser "go/parser"
	token "go/token"
	"os"
	filepath "path/filepath"
	strconv "strconv"
	strings "strings"
	testing "testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "-C" {
		name, err := gitExecutable()
		if err != nil {
			os.Exit(1)
		}
		os.Exit(runSystemGit(name))
	}
	os.Exit(m.Run())
}

func TestRefPublication(t *testing.T) {
	t.Run("CasRefNoDeref", checkCasRefNoDeref)
	t.Run("GitPushCommitToBranch", checkGitPushCommitToBranch)
	t.Run("PullBranchPublication", checkPullBranchPublication)
	t.Run("GitHubRepo", checkGitHubRepo)
	t.Run("GitHubRepoSystemConfig", checkGitHubRepoSystemConfig)
}

func checkGitHubRepoSystemConfig(t *testing.T) {
	for _, tc := range []struct{ rewrite, want string }{
		{"", "github.com/team/repo"},
		{"pushInsteadOf", ""},
		{"insteadOf", "github.com/other/repo"},
	} {
		t.Run(tc.rewrite, func(t *testing.T) {
			r, dir, _ := repository(t)
			gitTest(t, dir, "config", "remote.origin.url", "https://github.com/team/repo.git")
			config := ""
			if tc.rewrite != "" {
				config = "[url \"https://github.com/other/repo.git\"]\n" + tc.rewrite + " = https://github.com/team/repo.git\n"
			}
			put(t, dir, ".theora/system.gitconfig", config)
			name, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			r.executable = name
			got, err := r.GitHubRepo(context.Background(), "origin")
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("system %s: got %q, %v; want %q", tc.rewrite, got, err, tc.want)
			}
		})
	}
}

func TestGitSafety(t *testing.T) {
	t.Run("safe command construction", checkGitArguments)
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"NoForbiddenGitArguments", checkNoForbiddenGitArguments},
		{"ForbiddenGitArgumentVariants", checkForbiddenGitArgumentVariants},
		{"GitClassTableIsNotAnArgument", checkGitClassTableIsNotAnArgument},
		{"CompareRef", checkCompareRef},
	} {
		t.Run(tc.name, tc.run)
	}
}
func checkCompareRef(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	if got, err := r.CompareRef(ctx, "goal", "task", ""); err != nil || got != "" {
		t.Fatal("absent compare ref", got, err)
	}
	path := taskTree(t, r, dir, base)
	put(t, path, "answer.txt", "arm answer\n")
	candidate := capture(t, r, path, 1)
	ref := "refs/theora-compare/goal/task"
	gitTest(t, dir, "update-ref", "refs/theora/main", base)
	gitTest(t, dir, "symbolic-ref", ref, "refs/theora/main")
	if got, err := r.CompareRef(ctx, "goal", "task", candidate); err != nil || got != candidate {
		t.Fatal("write compare candidate", got, err)
	}
	if got := gitTest(t, dir, "rev-parse", "refs/theora/main"); got != base {
		t.Fatal("compare write followed symbolic ref into integration", got)
	}
	if err := r.RemoveWorktree(ctx, path, "theora/g/t/a1"); err != nil {
		t.Fatal(err)
	}
	if got, err := r.CompareRef(ctx, "goal", "task", ""); err != nil || got != candidate {
		t.Fatal("cleanup lost compare candidate", got, err)
	}
	if got := gitTest(t, dir, "show", ref+":answer.txt"); got != "arm answer" {
		t.Fatal("retained wrong tree", got)
	}
	if _, err := r.CompareRef(ctx, "goal", "task", base); err != nil {
		t.Fatal("new attempt cannot replace candidate", err)
	}
	if got, err := r.CompareRef(ctx, "goal", "task", ""); err != nil || got != base {
		t.Fatal("replacement not visible", got, err)
	}
	checkCompareRefInput(t, r, dir, base, candidate)
}

func checkCompareRefInput(t *testing.T, r *Repo, dir, base, candidate string) {
	ctx := context.Background()
	for _, names := range [][2]string{{"", "task"}, {"goal", "bad..task"}, {"goal.lock", "task"}, {"goal", "bad\nname"}} {
		for _, commit := range []string{"", candidate} {
			if _, err := r.CompareRef(ctx, names[0], names[1], commit); err == nil {
				t.Fatal("accepted invalid compare ref", names, commit)
			}
		}
	}
	for _, commit := range []string{"HEAD", strings.Repeat("f", 40), gitTest(t, dir, "rev-parse", base+"^{tree}")} {
		if _, err := r.CompareRef(ctx, "goal", "task", commit); err == nil {
			t.Fatal("accepted invalid candidate", commit)
		}
	}
	if got, err := r.CompareRef(ctx, "goal", "task", ""); err != nil || got != base {
		t.Fatal("rejected input changed compare ref", got, err)
	}
}

func classCommandTable(file *ast.File, target *ast.BasicLit, value string) bool {
	if len(value) < 3 || value[0] != '|' || value[len(value)-1] != '|' {
		return false
	}
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok || group.Tok != token.CONST {
			continue
		}
		for _, item := range group.Specs {
			spec, ok := item.(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 || spec.Values[0] != target {
				continue
			}
			name := spec.Names[0].Name
			if name == "writeCommands" || name == "networkCommands" {
				return true
			}
		}
	}
	return false
}

func checkGitClassTableIsNotAnArgument(t *testing.T) {
	for _, tc := range []struct {
		source    string
		forbidden bool
	}{
		{`const writeCommands = "|reset|clean|"`, false},
		{`const networkCommands = "|fetch|push|ls-remote|"`, false},
		{`const otherCommands = "|reset|clean|push|"`, true},
		{`const writeCommands = "reset"`, true},
		{`const networkCommands = "push"`, true},
		{`var writeCommands = "|reset|clean|"`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "reset") }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "clean") }`, true},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "checkout", "--force", "--detach", head) }`, false},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "clean", "-ffdx") }`, false},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "clean", "-fd") }`, true},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "checkout", "--force", head) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "|fetch|push|ls-remote|") }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "push", "-u", remote, branch) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "push", "--", remote, branch) }`, false},
		{`func probe() { r.run(ctx, path, nil, nil, "push", "--force", remote, branch) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "remote", "get-url", "--push", "--all", remote) }`, false},
		{`func probe() { r.run(ctx, path, nil, nil, "remote", "set-url", "--push", "--all", remote) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "fetch", "get-url", "--push", "--all", remote) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "remote", "get-url", "--push", "--all", remote, extra) }`, true},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "arguments.go", "package gitops; "+tc.source, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			found = found || forbiddenGitArgument(file, lit, value)
			return true
		})
		if found != tc.forbidden {
			t.Fatalf("%s: forbidden=%v, want=%v", tc.source, found, tc.forbidden)
		}
	}
}

func checkNoForbiddenGitArguments(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	forceCount := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(value, "--force") {
				forceCount++
			}
			if forbiddenGitArgument(file, lit, value) {
				t.Errorf("%s: forbidden %q", path, value)
			}
			return true
		})
	}
	if forceCount != 2 {
		t.Fatalf("force calls: %d", forceCount)
	}
}

func forbiddenGitArgument(file *ast.File, lit *ast.BasicLit, value string) bool {
	if classCommandTable(file, lit, value) || detachedArgument(file, lit) {
		return false
	}
	for _, arg := range []string{"reset", "clean"} {
		if strings.Contains(value, arg) {
			return true
		}
	}
	if strings.Contains(value, "push") && !remoteURLArgument(file, lit) && (value != "push" || !pushArgument(file, lit)) {
		return true
	}
	return strings.Contains(value, "--force") && (value != "--force" || !removalArgument(file, lit))
}

func detachedArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	for _, decl := range file.Decls {
		method, ok := decl.(*ast.FuncDecl)
		if !ok || method.Name.Name != "CheckoutDetached" {
			continue
		}
		ast.Inspect(method.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 6 {
				return true
			}
			fn, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || fn.Sel.Name != "run" {
				return true
			}
			var args []string
			found := false
			for _, arg := range call.Args[4:] {
				found = found || arg == target
				switch value := arg.(type) {
				case *ast.BasicLit:
					args = append(args, value.Value)
				case *ast.Ident:
					args = append(args, value.Name)
				default:
					return true
				}
			}
			command := strings.Join(args, " ")
			allowed = allowed || found && (command == `"checkout" "--force" "--detach" head` || command == `"clean" "-ffdx"`)
			return true
		})
	}
	return allowed
}

func remoteURLArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 9 || call.Args[6] != target {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "run" {
			return true
		}
		for i, want := range []string{`"remote"`, `"get-url"`, `"--push"`, `"--all"`} {
			lit, ok := call.Args[i+4].(*ast.BasicLit)
			if !ok || lit.Value != want {
				return true
			}
		}
		allowed = true
		return true
	})
	return allowed
}

func pushArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 8 {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "run" || call.Args[4] != target {
			return true
		}
		for i, want := range []string{`"push"`, `"--"`, "remote", "branch"} {
			var value string
			switch arg := call.Args[i+4].(type) {
			case *ast.BasicLit:
				value = arg.Value
			case *ast.Ident:
				value = arg.Name
			}
			if i == 3 && value == "refspec" {
				continue
			}
			if value != want {
				return true
			}
		}
		allowed = true
		return true
	})
	return allowed
}

func checkForbiddenGitArgumentVariants(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args      string
		forbidden bool
		stash     bool
	}{
		{`"stash", "push", "--include-untracked", "--message", message`, true, true},
		{`"push", "--include-untracked", "--message", message`, true, true},
		{`"push", "--", "--include-untracked", "--message", message`, true, true},
		{`"reset --hard"`, true, false},
		{`"git clean -fd"`, true, false},
		{`"push origin main"`, true, false},
		{`"--force-with-lease"`, true, false},
		{`"worktree", "remove", "--force-with-lease"`, true, false},
		{`"branch", "--force"`, true, false},
		{`"worktree remove --force"`, true, false},
		{`"worktree", "remove", "--force"`, false, false},
		{`"merge", "--ff-only"`, false, false},
	} {
		call := "command("
		if tc.stash {
			call = "r.run(ctx, path, nil, nil, "
		}
		file, err := parser.ParseFile(token.NewFileSet(), "arguments.go", "package gitops; func probe() { "+call+tc.args+") }", 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				found = found || forbiddenGitArgument(file, lit, value)
			}
			return true
		})
		if found != tc.forbidden {
			t.Errorf("%s: forbidden=%v, want %v", tc.args, found, tc.forbidden)
		}
	}
}

func checkPullBranchPublication(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	gitTest(t, dir, "remote", "add", "origin", bare)
	prior := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "prior")
	if err := r.PushCommit(ctx, "origin", prior, "theora/g/t/a1"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ branch, want string }{{"theora/g/t/a1", prior}, {"absent", ""}} {
		if got, err := r.RemoteBranchHead(ctx, "origin", tc.branch); err != nil || got != tc.want {
			t.Fatal(tc.branch, got, err)
		}
	}
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "candidate\n")
	commit := capture(t, r, path, 1)
	joined, err := r.JoinCommit(ctx, commit, prior)
	if err != nil {
		t.Fatal(err)
	}
	if gitTest(t, dir, "rev-parse", joined+"^{tree}") != gitTest(t, dir, "rev-parse", commit+"^{tree}") || gitTest(t, dir, "show", "-s", "--format=%P", joined) != commit+" "+prior {
		t.Fatal("join must keep candidate tree and both parents")
	}
	if got := gitTest(t, dir, "show", "-s", "--format=%an <%ae>%n%B", joined); got != "Theora <theora@local>\nTheora PR update" {
		t.Fatal(got)
	}
	if err := r.PushCommit(ctx, "origin", joined, "theora/g/t/a1"); err != nil {
		t.Fatal("non-force join push", err)
	}
	for _, pair := range [][2]string{{"HEAD", prior}, {commit, "HEAD"}, {strings.Repeat("g", 40), prior}} {
		if _, err := r.JoinCommit(ctx, pair[0], pair[1]); err == nil {
			t.Fatal("accepted invalid commit", pair)
		}
	}
	checkRemotePullObject(t, r, dir, bare, base)
}

func checkRemotePullObject(t *testing.T, r *Repo, dir, bare, base string) {
	ctx := context.Background()
	pull := gitTest(t, bare, "commit-tree", base+"^{tree}", "-p", base, "-m", "remote pull")
	gitTest(t, bare, "update-ref", "refs/pull/12/head", pull)
	if _, err := r.CommitParents(ctx, pull); err == nil {
		t.Fatal("remote pull object already local")
	}
	if err := r.FetchPullHead(ctx, "origin", 12); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "rev-parse", "FETCH_HEAD"); got != pull {
		t.Fatal(got)
	}
	if got := gitTest(t, dir, "for-each-ref", "refs/pull/"); got != "" {
		t.Fatal("fetch created local pull ref", got)
	}
	for _, n := range []int{0, -1} {
		if err := r.FetchPullHead(ctx, "origin", n); err == nil {
			t.Fatal("accepted invalid pull number", n)
		}
	}
}

func checkGitHubRepo(t *testing.T) {
	for _, tc := range []struct {
		fetch, push []string
		want        string
	}{
		{[]string{"https://github.com/owner/repo"}, nil, "github.com/owner/repo"},
		{[]string{"https://github.com/owner/repo.git"}, nil, "github.com/owner/repo"},
		{[]string{"ssh://git@ghe.example/owner/repo"}, nil, "ghe.example/owner/repo"},
		{[]string{"ssh://git@ghe.example/owner/repo.git"}, nil, "ghe.example/owner/repo"},
		{[]string{"git@github.com:owner/repo"}, nil, "github.com/owner/repo"},
		{[]string{"git@github.com:owner/repo.git"}, nil, "github.com/owner/repo"},
		{[]string{"/local/repo"}, nil, ""},
		{[]string{"https://github.com/owner"}, nil, ""},
		{[]string{"https://github.com/owner/repo?query"}, nil, ""},
		{[]string{"https://github.com/owner/repo\n"}, nil, ""},
		{[]string{"https://github.com/owner/repo", "https://github.com/owner/other"}, nil, ""},
		{[]string{"https://github.com/owner/repo"}, []string{"https://github.com/owner/other"}, ""},
		{[]string{"https://github.com/owner/repo"}, []string{"https://github.com/owner/repo", "https://github.com/owner/repo"}, ""},
	} {
		t.Run(strings.Join(tc.fetch, ",")+strings.Join(tc.push, ","), func(t *testing.T) {
			r, dir, _ := repository(t)
			for _, address := range tc.fetch {
				gitTest(t, dir, "config", "--add", "remote.origin.url", address)
			}
			for _, address := range tc.push {
				gitTest(t, dir, "config", "--add", "remote.origin.pushurl", address)
			}
			got, err := r.GitHubRepo(context.Background(), "origin")
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func removalArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for i, arg := range call.Args {
			if arg != target || i < 2 {
				continue
			}
			first, ok1 := call.Args[i-2].(*ast.BasicLit)
			second, ok2 := call.Args[i-1].(*ast.BasicLit)
			if ok1 && ok2 && first.Value == `"worktree"` && second.Value == `"remove"` {
				allowed = true
			}
		}
		return true
	})
	return allowed
}
