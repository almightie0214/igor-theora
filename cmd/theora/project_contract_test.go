package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func projectHome(t *testing.T) string {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

type branchProject struct {
	projectStub
	head               string
	branches           []string
	change             func(string)
	refuse, refuseBack bool
}

func (r *branchProject) LocalIndex(ctx context.Context, index string, args ...string) (string, error) {
	switch args[0] {
	case "check-ref-format":
		if strings.Contains(args[2], " ") || strings.HasPrefix(args[2], "-") {
			return "", projectExitError{128}
		}
		return args[2], nil
	case "rev-parse":
		last := args[len(args)-1]
		if last == "HEAD" {
			if slices.Contains(args, "--abbrev-ref") {
				return r.head, nil
			}
			return strings.Repeat("a", 40), nil
		}
		if !slices.Contains(r.branches, strings.TrimPrefix(last, "refs/heads/")) {
			return "", projectExitError{1}
		}
	case "update-ref":
		r.branches = append(r.branches, strings.TrimPrefix(args[2], "refs/heads/"))
	case "symbolic-ref":
		return r.head, nil
	case "switch":
		return "", r.switchBranch(args)
	case "branch":
		r.branches = slices.DeleteFunc(r.branches, func(b string) bool { return b == args[2] })
	}
	return r.projectStub.LocalIndex(ctx, index, args...)
}

func (r *branchProject) AttachLocalOrigin(ctx context.Context, project, branch string) (bool, error) {
	if !slices.Contains(r.branches, branch) {
		return false, nil
	}
	return r.projectStub.AttachLocalOrigin(ctx, project, branch)
}

func (r *branchProject) switchBranch(args []string) error {
	r.calls = append(r.calls, projectCall{args: slices.Clone(args)})
	if r.refuse || (r.refuseBack && args[len(args)-1] == "develop") {
		return stubGitFailure
	}
	r.head = args[len(args)-1]
	if args[1] == "--detach" {
		r.head = ""
	}
	if args[1] == "-c" {
		r.branches = append(r.branches, r.head)
	}
	if r.change != nil {
		r.change(r.head)
	}
	return nil
}

func caseProjectBranchChoice(t *testing.T) {
	for _, mode := range []string{"develop", "existing", "new", "invalid", "duplicate", "switch-refused", "detached", "link", "new-link", "rollback-refused", "replan", "settings", "settings-default", "init", "missing"} {
		t.Run(mode, func(t *testing.T) { caseProjectBranchMode(t, mode) })
	}
}

func caseProjectBranchMode(t *testing.T, mode string) {
	projectHome(t)
	dir := t.TempDir()
	r := &branchProject{head: "develop", branches: []string{"develop", "topic"}}
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/develop\n")
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	a := arguments{project: dir}
	prepareBranchMode(t, mode, &a, r)
	dir = a.project
	inspect := func(context.Context, string) (projectRepository, string, []error) { return r, r.head, nil }
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), a, dir, &out, inspect, stubBoundary(&r.projectStub))
	if slices.Contains([]string{"invalid", "duplicate", "switch-refused", "detached", "link", "new-link", "rollback-refused"}, mode) {
		checkBranchRefusal(t, dir, mode, code, err, out.String(), r)
		return
	}
	passedAdd(t, code, err, out.String())
	checkBranchAdded(t, mode, a, r)
}

func checkBranchAdded(t *testing.T, mode string, a arguments, r *branchProject) {
	dir := a.project
	want := a.branch
	if want == "" {
		want = "develop"
	}
	if mode == "settings-default" {
		want = "topic"
	}
	if branch, err := readProjectBranch(dir); err != nil || branch != want {
		t.Fatal(branch, want, err)
	}
	if mode != "init" && mode != "missing" && r.head != want {
		t.Fatal("selected branch was not checked out", r.head)
	}
	if mode == "new" && !slices.Contains(r.branches, a.branch) {
		t.Fatal("new branch was not created", r.branches)
	}
	if mode == "settings" {
		cfg, err := config.Load(projectConfigPath(dir))
		designOK(t, err)
		if cfg.Project.HarnessContract != filepath.Join(dir, "harness.md") {
			t.Fatal("lost project settings", cfg.Project.HarnessContract)
		}
	}
	if mode == "replan" {
		if readFileString(t, filepath.Join(dir, ".gitignore")) != ".theora/\n" {
			t.Fatal("selected branch ignore was not planned")
		}
		if _, err := os.Stat(filepath.Join(dir, "theora.gate.json")); err != nil {
			t.Fatal("selected branch gate was not planned", err)
		}
	}
}

func prepareBranchMode(t *testing.T, mode string, a *arguments, r *branchProject) {
	switch mode {
	case "existing", "replan", "settings", "detached", "link", "rollback-refused":
		a.branch = "topic"
	case "new", "new-link":
		a.branch, a.newBranch = "theora-main", true
	case "invalid":
		a.branch, a.newBranch = "bad name", true
	case "duplicate":
		a.branch, a.newBranch = "topic", true
	case "switch-refused":
		a.branch, r.refuse = "topic", true
	case "init", "missing":
		designOK(t, os.RemoveAll(filepath.Join(a.project, ".git")))
		a.branch = "trunk"
		if mode == "missing" {
			a.project = filepath.Join(a.project, "fresh")
		}
	}
	if mode == "settings" || mode == "settings-default" {
		writeTestFile(t, projectConfigPath(a.project), string(mustJSON(t, map[string]any{"project": map[string]any{"branch": "develop", "harness_contract": filepath.Join(a.project, "harness.md")}})))
		if mode == "settings-default" {
			writeTestFile(t, projectConfigPath(a.project), `{"project":{"branch":"topic"}}`)
		}
	}
	if mode == "detached" {
		r.head = ""
	}
	if mode == "rollback-refused" {
		r.refuseBack = true
	}
	if mode == "replan" {
		writeTestFile(t, filepath.Join(a.project, ".gitignore"), ".theora/\n")
		writeTestFile(t, filepath.Join(a.project, "theora.gate.json"), `{"commands":[]}`)
		r.change = func(string) {
			designOK(t, os.Remove(filepath.Join(a.project, ".gitignore")))
			designOK(t, os.Remove(filepath.Join(a.project, "theora.gate.json")))
		}
	}
	if slices.Contains([]string{"link", "new-link", "detached", "rollback-refused"}, mode) {
		external := t.TempDir()
		r.change = func(head string) {
			if head == "develop" || head == "" {
				designOK(t, os.Remove(filepath.Join(a.project, ".theora")))
				return
			}
			if !projectLink(t, external, filepath.Join(a.project, ".theora")) {
				// Wrong type exercises the same pre-write validation on systems without links.
				writeTestFile(t, filepath.Join(a.project, ".theora"), "not a directory")
			}
		}
	}
}

func checkBranchRefusal(t *testing.T, dir, mode string, code int, err error, out string, r *branchProject) {
	if code == 0 || err == nil {
		t.Fatal("branch refusal succeeded", code, err, out)
	}
	want := "develop"
	if mode == "detached" {
		want = ""
	}
	if mode == "rollback-refused" {
		want = "topic"
		if !strings.Contains(out, "원래 HEAD develop로 되돌리지 못했다, 지금 topic") {
			t.Fatal("lost rollback error", out)
		}
	}
	if r.head != want {
		t.Fatal("original HEAD was not restored", r.head, want, out)
	}
	if mode == "new-link" && slices.Contains(r.branches, "theora-main") {
		t.Fatal("failed new branch was not deleted", r.branches)
	}
	checkBranchWriteFree(t, dir, r)
	if mode == "detached" && !slices.ContainsFunc(r.calls, func(c projectCall) bool {
		return slices.Equal(c.args, []string{"switch", "--detach", strings.Repeat("a", 40)})
	}) {
		t.Fatal("detached HEAD lost its commit", r.calls)
	}
	if mode == "switch-refused" && !strings.Contains(err.Error(), "permission_denied") {
		t.Fatal("lost Git cause", err)
	}
}

func checkBranchWriteFree(t *testing.T, dir string, r *branchProject) {
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora/data/core.sqlite3", ".theora/config/theora.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Fatal("refused add wrote", name)
		}
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("refused add wrote registry", registry)
	}
	if slices.ContainsFunc(r.calls, func(c projectCall) bool { return c.args[0] == "update-ref" }) {
		t.Fatal("refused add committed", r.calls)
	}
}

func caseProjectAddBranch(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name, settings, head string
		hasSettings, hasRepo bool
		want                 string
	}{
		{"head-main", "", "main", false, true, "main"},
		{"head-master", "", "master", false, true, "master"},
		{"head-other", "", "topic", false, true, "topic"},
		{"head-detached", "", "", false, true, ""},
		{"settings-win", "develop", "develop", true, true, "develop"},
		{"settings-head-mismatch", "develop", "main", true, true, "develop"},
		{"init-main", "", "", false, false, "main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			branch, failures := projectBranch(tc.head, tc.settings, tc.hasSettings, tc.hasRepo)
			if branch != tc.want || (len(failures) == 0) != (tc.want != "") {
				t.Fatal(branch, failures)
			}
		})
	}
	projectHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/topic\n")
	blocked := func(context.Context, string) (projectRepository, string, []error) {
		return &projectStub{}, "topic", nil
	}
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, blocked, stubBoundary(&projectStub{}))
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 {
		t.Fatal("topic branch was not registered", registry)
	}
}

func caseProjectBranchSettings(t *testing.T) {
	for _, mode := range []string{"omitted", "explicit", "init", "duplicate", "noncanonical"} {
		t.Run(mode, func(t *testing.T) {
			projectHome(t)
			dir := t.TempDir()
			r := &branchProject{head: "develop", branches: []string{"develop", "topic"}}
			if mode != "init" {
				writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/develop\n")
			}
			project := map[string]any{"branch": "develop"}
			if mode == "explicit" {
				project["role_contracts"] = t.TempDir()
				project["harness_contract"] = filepath.Join(t.TempDir(), "AGENTS.md")
			}
			before := string(mustJSON(t, map[string]any{"project": project}))
			if mode == "duplicate" {
				before = `{"project":{"branch":"develop"},"project":{"harness_contract":""}}`
			}
			if mode == "noncanonical" {
				before = `{"PROJECT":{"branch":"develop","harness_contract":""}}`
			}
			writeTestFile(t, projectConfigPath(dir), before)
			inspect := func(context.Context, string) (projectRepository, string, []error) { return r, r.head, nil }
			var out bytes.Buffer
			code, err := projectAddWithGit(contractContext(t), arguments{project: dir, branch: "topic"}, dir, &out, inspect, stubBoundary(&r.projectStub))
			if mode == "duplicate" || mode == "noncanonical" {
				if code == 0 || err == nil || readFileString(t, projectConfigPath(dir)) != before {
					t.Fatal("ambiguous partial save changed the file", code, err, out.String())
				}
				return
			}
			passedAdd(t, code, err, out.String())
			project["branch"] = "topic"
			var saved map[string]map[string]any
			designOK(t, json.Unmarshal([]byte(readFileString(t, projectConfigPath(dir))), &saved))
			if !reflect.DeepEqual(saved, map[string]map[string]any{"project": project}) {
				t.Fatal("branch update changed stored fields or their omission", saved, project)
			}
		})
	}
}

func hostProjectSettings(t *testing.T) {
	for _, mode := range []string{"branch change", "removed and readded before refresh", "unreadable settings"} {
		t.Run(mode, func(t *testing.T) {
			h, _ := newHostFixture(t)
			ctx := contractContext(t)
			entry := hostEntry(t, "project")
			key := strings.ToLower(entry.Path)
			hostRegistry(t, entry)
			designOK(t, h.refresh(ctx))
			old := h.projects[key]
			designOK(t, h.refresh(ctx))
			if h.projects[key] != old || old.left != nil {
				t.Fatal("unchanged project settings caused reentry")
			}
			cfg := config.Default(entry.Path, config.DefaultRoles(entry.Path))
			cfg.Project.Branch = "develop"
			if mode == "removed and readded before refresh" {
				hostRegistry(t)
				hostRegistry(t, entry)
			}
			if mode == "unreadable settings" {
				designOK(t, os.Remove(projectConfigPath(entry.Path)))
			} else {
				designOK(t, config.SaveProject(projectConfigPath(entry.Path), cfg.Project))
			}
			checkHostSettingsDeparture(t, h, entry, old)
			if mode == "unreadable settings" {
				designOK(t, h.update(ctx, false))
				if h.projects[key] != nil || readHostState(t, h)[0].Status != "unavailable" {
					t.Fatal("missing settings did not isolate the project")
				}
				designOK(t, config.SaveProject(projectConfigPath(entry.Path), cfg.Project))
			}
			designOK(t, h.update(ctx, false))
			if next := h.projects[key]; next == nil || next == old || next.deps.Branch != "develop" || readHostState(t, h)[0].Status != "running" {
				t.Fatal("project did not reenter with its new integration branch")
			}
		})
	}
}

func checkHostSettingsDeparture(t *testing.T, h *engineHost, entry projectEntry, old *hostProject) {
	ctx := contractContext(t)
	key := strings.ToLower(entry.Path)
	designOK(t, h.refresh(ctx))
	if h.projects[key] != old || old.left == nil || readHostState(t, h)[0].Status != "leaving" {
		t.Fatal("changed settings did not drain the existing engine")
	}
	select {
	case err := <-old.left:
		designOK(t, err)
		old.left <- err
	case <-ctx.Done():
		t.Fatal("old engine did not join")
	}
	if _, err := old.deps.Store.ExecutionControl(ctx); err == nil {
		t.Fatal("old store remained open after leaving")
	}
	h.collect()
	if h.projects[key] != nil {
		t.Fatal("completed engine was not collected")
	}
}
