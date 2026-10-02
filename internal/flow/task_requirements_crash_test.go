package flow

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestTaskRequirementsAbruptProcessExit(t *testing.T) {
	if stage := os.Getenv("THEORA_REQUIREMENTS_CRASH_STAGE"); stage != "" {
		requirementsCrashChild(t, stage, os.Getenv("THEORA_REQUIREMENTS_CRASH_DB"))
		return
	}
	path := filepath.Join(t.TempDir(), "requirements.sqlite")
	for _, stage := range []string{"approved", "before-adoption", "after-adoption"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTaskRequirementsAbruptProcessExit$")
		cmd.Env = append(os.Environ(), "THEORA_REQUIREMENTS_CRASH_STAGE="+stage, "THEORA_REQUIREMENTS_CRASH_DB="+path)
		output, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 73 {
			t.Fatalf("%s: %v %s", stage, err, output)
		}
		assertRequirementsCrashState(t, path, stage == "after-adoption")
	}
}

func requirementsCrashChild(t *testing.T, stage, path string) {
	t.Helper()
	r, err := Open(t.Context(), fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	b := scopeFixture().Bundle
	caller := ExecutionControlCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "crash-test"}
	if stage == "approved" {
		if _, err = r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
			t.Fatal(err)
		}
		if err = r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
			t.Fatal(err)
		}
		approveRequirements(t, r, b, caller, "crash-amendment", "new requirements after restart")
	} else {
		_, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, "crash-amendment", func(sources []WorkRecoveryBinding, commit func([]WorkRecoveryBinding) error) error {
			if stage == "before-adoption" {
				os.Exit(73)
			}
			if e := commit(sources); e != nil {
				return e
			}
			os.Exit(73) // committed adoption; caller never receives the result
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	os.Exit(73) // no Shutdown, DB Close or test cleanup
}

func assertRequirementsCrashState(t *testing.T, path string, adopted bool) {
	t.Helper()
	db := fileDatabase(t, path)
	r, err := Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Shutdown()
	defer db.Close()
	b := scopeFixture().Bundle
	q, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || len(q.Amendments) != 1 {
		t.Fatal(q, err)
	}
	expected := "approved_pending"
	if adopted {
		expected = "adopted"
	}
	if q.Amendments[0].State != expected {
		t.Fatal(q)
	}
	if !adopted {
		return
	}
	caller := ExecutionControlCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "crash-test"}
	replay, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, "crash-amendment", func([]WorkRecoveryBinding, func([]WorkRecoveryBinding) error) error {
		t.Fatal("adoption replay invoked writer guard")
		return nil
	})
	if err != nil || replay.State != "adopted" || replay.RequirementsRevision != q.RequirementsRevision || q.Effective != "new requirements after restart" {
		t.Fatal(replay, q, err)
	}
}
