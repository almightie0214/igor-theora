package flow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Concatenate deliberately: filepath.Join would erase the component under test.
func TestPhysicalWritePathRejectsParentTraversal(t *testing.T) {
	root := t.TempDir()
	for _, suffix := range []string{"/../file", "/missing/../file", "/missing/../../file"} {
		path := root + suffix
		if _, err := physicalWritePath(path); err == nil {
			t.Errorf("parent traversal accepted: %q", path)
		}
		if os.PathSeparator == '\\' {
			path = strings.ReplaceAll(path, "/", "\\")
			if _, err := physicalWritePath(path); err == nil {
				t.Errorf("native parent traversal accepted: %q", path)
			}
		}
	}
}

func TestResourceParentTraversalAdmissionAndAuthority(t *testing.T) {
	ctx := context.Background()
	r, b := resourceRuntime(t)
	root := t.TempDir()
	// This path is unsafe even before the prospective directory is created.
	unsafe := root + "/missing/../file"
	safe := filepath.Join(root, "file")
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "unsafe", Resources: map[WorkID]ExecutionResources{
		currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, "n-a"): {WritePaths: []string{unsafe}}, currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[1].ID}, "n-b"): {WritePaths: []string{safe}},
	}}
	if receipt, err := r.Claim(ctx, c); err == nil {
		t.Fatalf("ambiguous claim admitted: %+v", receipt)
	}
	for _, table := range []string{"flow_executions", "flow_execution_resources"} {
		var count int
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial %s: %d %v", table, count, err)
		}
	}
	c.CommandID = "safe"
	c.Resources[currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, "n-a")] = ExecutionResources{WritePaths: []string{root}}
	receipt, err := r.Claim(ctx, c)
	if err != nil || receipt.Request == nil {
		t.Fatalf("safe claim: %+v %v", receipt, err)
	}
	if err = r.ValidateExecutionResources(ctx, *receipt.Request, ExecutionResources{WritePaths: []string{unsafe}}); err == nil {
		t.Fatal("ambiguous authority accepted")
	}
	if err = r.ValidateExecutionResources(ctx, *receipt.Request, ExecutionResources{WritePaths: []string{safe}}); err != nil {
		t.Fatal(err)
	}
}

func TestSymlinkParentTraversalCannotBypassResourceLease(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	shared := filepath.Join(root, "shared")
	for _, dir := range []string{work, filepath.Join(shared, "sub")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(work, "link")
	createResourceDirectoryLink(t, filepath.Join(shared, "sub"), link)
	// The filesystem may resolve this under shared, not under work. Both existing
	// targets and missing descendants must fail closed without lexical cleaning.
	if err := os.WriteFile(filepath.Join(shared, "file"), []byte("shared"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"/../file", "/../new/file"} {
		assertSymlinkParentLeaseRejected(t, work, shared, link+suffix)
	}
}

func createResourceDirectoryLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	} else if os.PathSeparator != '\\' {
		t.Fatal(err)
	}
	// Directory junctions exercise EvalSymlinks on Windows without the symlink
	// privilege. Arguments are private testing paths, not external input.
	output, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("directory junction: %v: %s", err, output)
	}
}

func assertSymlinkParentLeaseRejected(t *testing.T, work, shared, unsafe string) {
	t.Helper()
	ctx := context.Background()
	r, b := resourceRuntime(t)
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "safe", Resources: map[WorkID]ExecutionResources{
		currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, "n-a"): {WritePaths: []string{shared}}, currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[1].ID}, "n-b"): {WritePaths: []string{work}},
	}}
	first, err := r.Claim(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatalf("shared claim: %+v %v", first, err)
	}
	c.CommandID = "unsafe"
	c.Resources[currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[1].ID}, "n-b")] = ExecutionResources{WritePaths: []string{unsafe}}
	if receipt, err := r.Claim(ctx, c); err == nil {
		t.Fatalf("symlink parent overlaps active shared lease: %+v", receipt)
	}
	c.CommandID = "work"
	c.Resources[currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[1].ID}, "n-b")] = ExecutionResources{WritePaths: []string{work}}
	second, err := r.Claim(ctx, c)
	if err != nil || second.Request == nil {
		t.Fatalf("work claim: %+v %v", second, err)
	}
	if err = r.ValidateExecutionResources(ctx, *second.Request, ExecutionResources{WritePaths: []string{unsafe}}); err == nil {
		t.Fatal("work lease authorized symlink parent traversal into shared")
	}
}
