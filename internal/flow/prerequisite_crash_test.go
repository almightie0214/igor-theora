package flow

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type prerequisiteCrashInput struct {
	Path, Phase string
	Command     PrerequisiteCommand
}

func TestPrerequisiteProcessCrash(t *testing.T) {
	if input := os.Getenv("THEORA_PREREQUISITE_CRASH"); input != "" {
		prerequisiteCrashChild(t, input)
		return
	}
	for _, phase := range []string{"before-apply", "after-apply", "after-release"} {
		t.Run(phase, func(t *testing.T) {
			r, blocked := prerequisiteBlocked(t)
			command := acceptPrerequisiteDesign(t, r, blocked)
			var seq int
			var name, path string
			if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
				t.Fatal(err)
			}
			before := developmentCounts(t, r)
			input := filepath.Join(t.TempDir(), "input.json")
			if err := os.WriteFile(input, canonicalJSON(prerequisiteCrashInput{path, phase, command}), 0600); err != nil {
				t.Fatal(err)
			}
			if err := r.store.db.Close(); err != nil {
				t.Fatal(err)
			}
			child := exec.Command(os.Args[0], "-test.run=^TestPrerequisiteProcessCrash$")
			child.Env = append(os.Environ(), "THEORA_PREREQUISITE_CRASH="+input)
			output, err := child.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
				t.Fatalf("child did not interrupt: %v %s", err, output)
			}
			r, err = Open(context.Background(), fileDatabase(t, path))
			if err != nil {
				t.Fatal(err)
			}
			if phase == "before-apply" && !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("uncommitted change survived")
			}
			if err = r.Initialize(context.Background(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			applied, err := r.ApplyPrerequisite(context.Background(), command)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = r.ReleasePrerequisite(context.Background(), PrerequisiteRequest{Project: command.Project, Source: command.Source, CommandID: "release"}); err != nil {
				t.Fatal(err)
			}
			assertPrerequisiteContinuation(t, r, blocked, applied)
		})
	}
}

func prerequisiteCrashChild(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var input prerequisiteCrashInput
	if err = json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	r, err := Open(context.Background(), fileDatabase(t, input.Path))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(context.Background(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if input.Phase == "before-apply" {
		os.Exit(73)
	}
	if _, err = r.ApplyPrerequisite(context.Background(), input.Command); err != nil {
		t.Fatal(err)
	}
	if input.Phase == "after-release" {
		if _, err = r.ReleasePrerequisite(context.Background(), PrerequisiteRequest{Project: input.Command.Project, Source: input.Command.Source, CommandID: "release"}); err != nil {
			t.Fatal(err)
		}
	}
	os.Exit(73)
}
