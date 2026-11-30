package gitops

import (
	"context"
	"fmt"
	ast "go/ast"
	parser "go/parser"
	token "go/token"
	"os"
	filepath "path/filepath"
	strconv "strconv"
	strings "strings"
	testing "testing"
)

// 테스트가 쓰는 경로와 사용자 Git 설정은 checkout 밖 한 루트에서 프로세스마다 한 번 정한다.
var testRootDir string

func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "-C" {
		name, err := gitExecutable()
		if err != nil {
			os.Exit(1)
		}
		os.Exit(runSystemGit(name))
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		panic(err)
	}
	// 사용자 캐시는 checkout 밖이라 사용자 전역 Git 설정과 상위 저장소를 보지 않는다.
	parent := filepath.Join(cache, "theora-gitops-test")
	if err := os.MkdirAll(parent, 0700); err != nil {
		panic(err)
	}
	root, err := os.MkdirTemp(parent, "run-")
	if err != nil {
		panic(err)
	}
	testRootDir = root
	home := filepath.Join(root, "home")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home,
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_SYSTEM": os.DevNull,
	} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(root); err != nil {
		fmt.Fprintln(os.Stderr, "test root cleanup:", err)
	}
	os.Exit(code)
}

func TestRefPublication(t *testing.T) {
	t.Parallel()
	t.Run("IntegrationHeadWithoutUpstream", checkIntegrationHeadWithoutUpstream)
	t.Run("AttachLocalOrigin", checkAttachLocalOrigin)
	t.Run("AttachLocalOriginUnborn", checkLocalOriginUnborn)
	t.Run("AttachLocalOriginObjectFormat", checkLocalOriginObjectFormat)
	t.Run("AttachLocalOriginBounds", checkLocalOriginBounds)
	t.Run("GitPushCommitToBranch", checkGitPushCommitToBranch)
	t.Run("GitHubRepo", checkGitHubRepo)
	t.Run("GitHubRepoSystemConfig", checkGitHubRepoSystemConfig)
}

// A remote key selects an upstream, but only an existing tracking ref completes it.
func checkConfiguredUpstream(t *testing.T, r *Repo, dir string) {
	ctx := context.Background()
	if remote, ok, err := r.Remote(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("configured remote %q %v %v", remote, ok, err)
	}
	if remote, ok, err := r.Upstream(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("complete upstream %q %v %v", remote, ok, err)
	}
	gitTest(t, dir, "update-ref", "-d", "refs/remotes/origin/main")
	if _, ok, err := r.Upstream(ctx, "main"); err != nil || ok {
		t.Fatalf("upstream without a tracking ref reported complete: %v %v", ok, err)
	}
	gitTest(t, dir, "config", "--unset", "branch.main.remote")
	if _, ok, err := r.Remote(ctx, "main"); err != nil || ok {
		t.Fatalf("absent remote key reported one: %v %v", ok, err)
	}
}

func checkGitHubRepoSystemConfig(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ rewrite, want string }{
		{"", "github.com/team/repo"},
		{"pushInsteadOf", ""},
		{"insteadOf", "github.com/other/repo"},
	} {
		t.Run(tc.rewrite, func(t *testing.T) {
			t.Parallel()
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

// 프로세스 환경 자체를 검사하는 사례만 직렬 최상위에 모은다. 자기 저장소를 쓰는 사례는 병렬 최상위로 나간다.
func TestGitSafety(t *testing.T) {
	t.Run("safe command construction", checkGitArguments)
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"NoForbiddenGitArguments", checkNoForbiddenGitArguments},
		{"ForbiddenGitArgumentVariants", checkForbiddenGitArgumentVariants},
		{"GitClassTableIsNotAnArgument", checkGitClassTableIsNotAnArgument},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestCompareRef(t *testing.T) {
	t.Parallel()
	checkCompareRef(t)
}

func checkCompareRef(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	if got, err := r.CompareRef(ctx, "G-1", "T-1", ""); err != nil || got != "" {
		t.Fatal("absent compare ref", got, err)
	}
	path := taskTree(t, r, dir, base)
	put(t, path, "answer.txt", "arm answer\n")
	candidate := capture(t, r, path, 1)
	ref := "refs/theora-compare/G-1/T-1"
	gitTest(t, dir, "update-ref", "refs/theora/main", base)
	gitTest(t, dir, "symbolic-ref", ref, "refs/theora/main")
	if got, err := r.CompareRef(ctx, "G-1", "T-1", candidate); err != nil || got != candidate {
		t.Fatal("write compare candidate", got, err)
	}
	if got := gitTest(t, dir, "rev-parse", "refs/theora/main"); got != base {
		t.Fatal("compare write followed symbolic ref into integration", got)
	}
	if err := r.RemoveWorktree(ctx, path, "theora/G-1/T-1/a1"); err != nil {
		t.Fatal(err)
	}
	if got, err := r.CompareRef(ctx, "G-1", "T-1", ""); err != nil || got != candidate {
		t.Fatal("cleanup lost compare candidate", got, err)
	}
	if got := gitTest(t, dir, "show", ref+":answer.txt"); got != "arm answer" {
		t.Fatal("retained wrong tree", got)
	}
	if _, err := r.CompareRef(ctx, "G-1", "T-1", base); err != nil {
		t.Fatal("new attempt cannot replace candidate", err)
	}
	if got, err := r.CompareRef(ctx, "G-1", "T-1", ""); err != nil || got != base {
		t.Fatal("replacement not visible", got, err)
	}
	checkCompareRefInput(t, r, dir, base, candidate)
}

func checkCompareRefInput(t *testing.T, r *Repo, dir, base, candidate string) {
	ctx := context.Background()
	for _, names := range [][2]string{{"", "T-1"}, {"G-1", "bad..task"}, {"goal", "T-1"}, {"G-1", "task"}, {"G-0", "T-1"}, {"G-1", "T-0"}, {"G-1", "bad\nname"}} {
		for _, commit := range []string{"", candidate} {
			if _, err := r.CompareRef(ctx, names[0], names[1], commit); err == nil {
				t.Fatal("accepted invalid compare ref", names, commit)
			}
		}
	}
	for _, commit := range []string{"HEAD", strings.Repeat("f", 40), gitTest(t, dir, "rev-parse", base+"^{tree}")} {
		if _, err := r.CompareRef(ctx, "G-1", "T-1", commit); err == nil {
			t.Fatal("accepted invalid candidate", commit)
		}
	}
	if got, err := r.CompareRef(ctx, "G-1", "T-1", ""); err != nil || got != base {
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

func checkGitHubRepo(t *testing.T) {
	t.Parallel()
	t.Run("address", checkGitHubAddress)
	t.Run("lookup", checkGitHubRepoLookup)
}

// URL 문법 판단은 순수 함수가 소유하고, 저장소가 필요한 것은 조회·정규화 경계뿐이다.
func checkGitHubAddress(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		address, want string
	}{
		{"https://github.com/owner/repo", "github.com/owner/repo"},
		{"https://github.com/owner/repo.git", "github.com/owner/repo"},
		{"ssh://git@ghe.example/owner/repo", "ghe.example/owner/repo"},
		{"ssh://git@ghe.example/owner/repo.git", "ghe.example/owner/repo"},
		{"git@github.com:owner/repo", "github.com/owner/repo"},
		{"git@github.com:owner/repo.git", "github.com/owner/repo"},
		{"/local/repo", ""},
		{"https://github.com/owner", ""},
		{"https://github.com/owner/repo?query", ""},
	} {
		got, err := githubAddress(tc.address)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("address %q: got %q, %v; want %q", tc.address, got, err, tc.want)
		}
	}
}

// 조회한 출력을 하나의 게시 주소로 정규화하는 판단은 실제 Git 출력을 거쳐야 한다.
func checkGitHubRepoLookup(t *testing.T) {
	r, dir, _ := repository(t)
	ctx := context.Background()
	const repo, other = "https://github.com/owner/repo", "https://github.com/owner/other"
	for i, tc := range []struct {
		fetch, push []string
		want        string
	}{
		{[]string{repo}, nil, "github.com/owner/repo"},
		{[]string{repo + "\n"}, nil, ""},
		{[]string{repo}, []string{other}, ""},
		{[]string{repo}, []string{repo, repo}, ""},
		{[]string{repo, other}, nil, ""},
	} {
		remote := "origin" + strconv.Itoa(i)
		for _, address := range tc.fetch {
			gitTest(t, dir, "config", "--add", "remote."+remote+".url", address)
		}
		for _, address := range tc.push {
			gitTest(t, dir, "config", "--add", "remote."+remote+".pushurl", address)
		}
		got, err := r.GitHubRepo(ctx, remote)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("fetch %v push %v: got %q, %v; want %q", tc.fetch, tc.push, got, err, tc.want)
		}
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
