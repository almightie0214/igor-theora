package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func secretReadFixture(t *testing.T) (Spec, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	base := filepath.Join(home, ".theora")
	secret, sibling := filepath.Join(base, "secrets"), filepath.Join(base, "config")
	putSkillText(t, filepath.Join(secret, "sub", "page"), "needle confidential")
	putSkillText(t, filepath.Join(sibling, "page"), "needle public")
	s := Spec{Role: "implementer", Worktree: t.TempDir(), ReadDeny: []string{secret}}
	putSkillText(t, filepath.Join(s.Worktree, "local"), "needle local")
	return s, secret, sibling
}

func requireReadDenial(t *testing.T, s Spec, tool, path string) {
	t.Helper()
	args := map[string]any{"path": path}
	if tool == "search" {
		args["pattern"] = "needle"
	}
	out, denied := invokeTool(t, s, tool, args)
	if !denied || !strings.HasPrefix(out, "tool_denied:") || !strings.Contains(out, jsonString(path)) ||
		strings.Contains(out, "confidential") || strings.Contains(out, "has [") || strings.Contains(out, "fatal:") {
		t.Fatalf("%s %q: %q denied=%v", tool, path, out, denied)
	}
}

func checkSecretPathIdentities(t *testing.T) {
	s, secret, sibling := secretReadFixture(t)
	searchGit(t, Spec{Worktree: sibling}, "init", "-q")
	for _, prefix := range []string{"", `\\?\`} {
		t.Run(prefix+"absolute", func(t *testing.T) {
			base := prefix + secret
			if !filepath.IsAbs(base) {
				t.Skip("path spelling is not absolute on this filesystem")
			}
			for _, tc := range []struct{ tool, path string }{
				{"read_file", filepath.Join(base, "sub", "page")},
				{"read_file", filepath.Join(base, "sub", "missing")},
				{"list_dir", base}, {"list_dir", filepath.Join(base, "sub")},
				{"search", base}, {"search", filepath.Join(base, "sub")},
			} {
				t.Run(tc.tool+tc.path, func(t *testing.T) {
					e := &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("fatal: Git must not run") }}
					s.executor = e
					requireReadDenial(t, s, tc.tool, tc.path)
					if len(e.gitCalls) != 0 {
						t.Fatalf("denied alias invoked Git: %v", e.gitDirs)
					}
				})
			}
			// The same volume spelling remains usable for non-secret files.
			s.executor = nil
			path := filepath.Join(prefix+sibling, "page")
			out, denied := invokeTool(t, s, "read_file", map[string]any{"path": path})
			if denied || !strings.Contains(out, "1: needle public") {
				t.Fatalf("public alias read: %q denied=%v", out, denied)
			}
			out, denied = invokeTool(t, s, "search", map[string]any{"path": prefix + sibling, "pattern": "needle"})
			if denied || out != path+":1:needle public\n" {
				t.Fatalf("public alias search: %q denied=%v", out, denied)
			}
			// Root identities must also agree when the policy uses the alias.
			s.ReadDeny = []string{base}
			requireReadDenial(t, s, "read_file", filepath.Join(secret, "sub", "page"))
			s.ReadDeny = []string{secret}
		})
	}
}

func checkSecretReads(t *testing.T) {
	s, secret, sibling := secretReadFixture(t)
	link := filepath.Join(sibling, "alias")
	toolDirectoryLink(t, secret, link)
	for _, dir := range []string{secret, filepath.Join(secret, "sub"), link, filepath.Join(link, "sub")} {
		requireReadDenial(t, s, "list_dir", dir)
	}
	parentLink := filepath.Join(sibling, "sub-alias")
	toolDirectoryLink(t, filepath.Join(secret, "sub"), parentLink)
	parent := parentLink + string(filepath.Separator) + ".."
	requireReadDenial(t, s, "list_dir", parent)
	requireReadDenial(t, s, "read_file", parent+string(filepath.Separator)+"missing")
	file := filepath.Join(secret, "sub", "page")
	for _, path := range []string{file, file + string(filepath.Separator), file + string(filepath.Separator) + ".",
		filepath.Join(link, "sub", "page"), filepath.Join(secret, "missing", "page")} {
		requireReadDenial(t, s, "read_file", path)
	}
	out, denied := invokeTool(t, s, "list_dir", map[string]any{"path": filepath.Dir(secret)})
	if denied || !strings.Contains(out, "secrets/") {
		t.Fatalf("parent listing: %q denied=%v", out, denied)
	}
	out, denied = invokeTool(t, s, "read_file", map[string]any{"paths": []string{file, filepath.Join(sibling, "page"), "local"}})
	parts := strings.Split(out, "\n\n")
	if !denied || len(parts) != 3 || !strings.HasPrefix(parts[0], "tool_denied:") ||
		!strings.Contains(parts[1], "1: needle public") || !strings.Contains(parts[2], "1: needle local") || strings.Contains(out, "confidential") {
		t.Fatalf("mixed paths: %q denied=%v", out, denied)
	}
	// The policy root itself may be a link, or may not exist yet.
	s.ReadDeny = []string{link}
	requireReadDenial(t, s, "read_file", file)
	s.ReadDeny = []string{filepath.Join(secret, "not-created")}
	requireReadDenial(t, s, "read_file", filepath.Join(secret, "not-created", "page"))
}

func checkSecretSearchRoots(t *testing.T) {
	s, secret, sibling := secretReadFixture(t)
	link := filepath.Join(sibling, "alias")
	toolDirectoryLink(t, filepath.Join(secret, "sub"), link)
	// Do not Join: lexical cleaning would hide the link/.. regression.
	parent := link + string(filepath.Separator) + ".."
	for _, git := range []bool{false, true} {
		if git {
			searchGit(t, Spec{Worktree: secret}, "init", "-q")
		}
		e := &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("fatal: Git must not run") }}
		s.executor = e
		for _, path := range []string{secret, filepath.Join(secret, "sub"), link, parent, parent + string(filepath.Separator) + "missing"} {
			requireReadDenial(t, s, "search", path)
		}
		if len(e.gitCalls) != 0 {
			t.Fatalf("denied roots invoked Git: %v", e.gitDirs)
		}
	}
	// A permitted link/.. must also search the checked physical directory.
	allowedSub := filepath.Join(sibling, "sub")
	putSkillText(t, filepath.Join(allowedSub, "unused"), "")
	allowedLink := filepath.Join(s.Worktree, "alias")
	toolDirectoryLink(t, allowedSub, allowedLink)
	s.executor = nil
	searchGit(t, Spec{Worktree: sibling}, "init", "-q")
	path := allowedLink + string(filepath.Separator) + ".."
	out, denied := invokeTool(t, s, "search", map[string]any{"path": path, "pattern": "needle public", "glob": "page"})
	if denied || !strings.Contains(out, path+string(filepath.Separator)+"page:1:needle public") {
		t.Fatalf("physical search target: %q denied=%v", out, denied)
	}
	s.executor = &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("fatal: Git must not run") }}
	path = filepath.Join(sibling, "loop")
	toolDirectoryLink(t, path, path)
	out, denied = invokeTool(t, s, "search", map[string]any{"path": path, "pattern": "needle"})
	if denied || !strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, jsonString(path)) || strings.Contains(out, "fatal:") {
		t.Fatalf("search resolution error lost request path: %q denied=%v", out, denied)
	}
}

func checkSecretSearchCandidates(t *testing.T) {
	s, secret, sibling := secretReadFixture(t)
	path := filepath.Join(sibling, "linked", "page")
	putSkillText(t, path, "before link")
	repo := Spec{Worktree: sibling}
	searchGit(t, repo, "init", "-q")
	searchGit(t, repo, "add", "-A")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, filepath.Join(secret, "sub"), filepath.Dir(path))
	// Git also lists the untracked directory symlink on Unix; select the page candidates on either OS.
	out, denied := invokeTool(t, s, "search", map[string]any{"path": sibling, "pattern": "needle", "glob": "page"})
	if denied || out != filepath.Join(sibling, "page")+":1:needle public\n[excluded 1 denied files]\n" {
		t.Fatalf("candidate exclusion: %q denied=%v", out, denied)
	}
	searchGit(t, s, "init", "-q")
	out, denied = invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || out != "local:1:needle local\n" {
		t.Fatalf("relative search changed: %q denied=%v", out, denied)
	}
}

func checkOutsideReadOff(t *testing.T) {
	s, _, sibling := secretReadFixture(t)
	searchGit(t, Spec{Worktree: sibling}, "init", "-q")
	s.OutsideReadOff = true
	e := &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("fatal: Git must not run") }}
	s.executor = e
	for _, tc := range []struct{ tool, path string }{
		{"read_file", filepath.Join(sibling, "page")}, {"list_dir", sibling}, {"search", sibling},
		{"read_file", filepath.Join(sibling, "missing")},
	} {
		requireReadDenial(t, s, tc.tool, tc.path)
	}
	if len(e.gitCalls) != 0 {
		t.Fatalf("disabled search invoked Git: %v", e.gitCalls)
	}
	out, denied := invokeTool(t, s, "read_file", map[string]any{"path": "local"})
	if denied || !strings.Contains(out, "1: needle local") {
		t.Fatalf("disabled outside changed relative read: %q denied=%v", out, denied)
	}
}

func checkSecretDenialLimit(t *testing.T) {
	fixture, secret, _ := secretReadFixture(t)
	s, p := testSpec(t)
	s.ReadDeny = fixture.ReadDeny
	s.Limits.NoProgressWindow = 100
	raw, err := json.Marshal(map[string]any{"path": secret, "pattern": "needle"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		p.responses = append(p.responses, response(call("search", string(raw))))
	}
	_, err = Run(t.Context(), s)
	assertFailure(t, err, "tool_denied")
	if len(p.requests) != 10 {
		t.Fatalf("denial count: %d requests", len(p.requests))
	}
}
