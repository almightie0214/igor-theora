package studio

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type taskMessageCrashFixture struct {
	Path     string
	Loop     LoopCommand
	Input    TaskMessageCommand
	Boundary TaskInputBoundary
}

func TestTaskMessageAbruptProcessExit(t *testing.T) {
	if fixturePath := os.Getenv("THEORA_TASK_INPUT_CRASH_FIXTURE"); fixturePath != "" {
		runTaskMessageCrashChild(t, fixturePath, os.Getenv("THEORA_TASK_INPUT_CRASH_STAGE"))
		os.Exit(73) // Deliberately skip DB Close, Shutdown, defers and testing cleanup.
	}
	for _, stage := range []string{"receipt", "empty", "included"} {
		t.Run(stage, func(t *testing.T) {
			f, file := createTaskMessageCrashFixture(t)
			child := exec.Command(os.Args[0], "-test.run=^TestTaskMessageAbruptProcessExit$")
			child.Env = append(os.Environ(), "THEORA_TASK_INPUT_CRASH_FIXTURE="+file, "THEORA_TASK_INPUT_CRASH_STAGE="+stage)
			output, err := child.CombinedOutput()
			var exited *exec.ExitError
			if !errors.As(err, &exited) || exited.ExitCode() != 73 {
				t.Fatalf("child did not reach committed crash boundary: %v\n%s", err, output)
			}
			_, s := openJournal(t, f.Path)
			assertTaskMessageCrashRecovery(t, s, f, stage)
		})
	}
}

func createTaskMessageCrashFixture(t *testing.T) (taskMessageCrashFixture, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "abrupt-input.sqlite")
	db, s := openJournal(t, path)
	m, err := admitSessionFixture(s, t.Context(), manifestFixture(t, s))
	if err != nil {
		t.Fatal(err)
	}
	c := LoopCommand{Lane: m.Admission.Lane, Run: m.ID}
	if _, fresh, err := s.beginLoop(t.Context(), c); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	o := m.Admission.Origin.WorkExecution
	input := TaskMessageCommand{Project: c.Lane.Room.Project, Goal: string(o.Goal), Task: string(o.Task), Command: "original", Body: "preserve exact original", RequirementsRevision: "1"}
	boundary := TaskInputBoundary{Project: input.Project, Goal: input.Goal, Task: input.Task, Target: string(o.WorkUnit), RequirementsRevision: "2", Requirements: "effective before exit", Eligible: true, AllowUntargeted: true}
	f := taskMessageCrashFixture{Path: path, Loop: c, Input: input, Boundary: boundary}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(filepath.Dir(path), "fixture.json")
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	return f, file
}

func runTaskMessageCrashChild(t *testing.T, path, stage string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f taskMessageCrashFixture
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	_, s := openJournal(t, f.Path)
	if stage == "empty" {
		if batch, err := s.bindLaneMessages(t.Context(), f.Loop.Lane, f.Loop.Run, "fixed", f.Boundary); err != nil || len(batch) != 0 {
			t.Fatal(batch, err)
		}
	}
	if _, err = s.SubmitTaskMessage(t.Context(), f.Input); err != nil {
		t.Fatal(err)
	}
	if stage == "included" {
		if batch, err := s.bindLaneMessages(t.Context(), f.Loop.Lane, f.Loop.Run, "fixed", f.Boundary); err != nil || len(batch) != 1 {
			t.Fatal(batch, err)
		}
	}
	late := f.Input
	late.Command = "late"
	late.Body = "after frozen boundary"
	if _, err = s.SubmitTaskMessage(t.Context(), late); err != nil {
		t.Fatal(err)
	}
}

func assertTaskMessageCrashRecovery(t *testing.T, s *Store, f taskMessageCrashFixture, stage string) {
	t.Helper()
	original, err := s.TaskMessage(t.Context(), f.Input.Project, f.Input.Goal, f.Input.Task, f.Input.Command)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.SubmitTaskMessage(t.Context(), f.Input)
	if err != nil || replay != original || original.Body != f.Input.Body {
		t.Fatal(original, replay, err)
	}
	if stage == "receipt" {
		if original.State != "waiting" || original.Invocation != "" {
			t.Fatal(original)
		}
		return
	}
	current := f.Boundary
	current.RequirementsRevision = "3"
	current.Requirements = "later effective requirements"
	batch, err := s.bindLaneMessages(t.Context(), f.Loop.Lane, f.Loop.Run, "fixed", current)
	if err != nil {
		t.Fatal(err)
	}
	if stage == "empty" {
		if len(batch) != 0 {
			t.Fatal("replay changed empty boundary", batch)
		}
	} else {
		assertTaskMessageCrashInclusion(t, batch, original)
	}
	late, err := s.TaskMessage(t.Context(), f.Input.Project, f.Input.Goal, f.Input.Task, "late")
	if err != nil || late.State != "waiting" || late.Invocation != "" {
		t.Fatal(late, err)
	}
}

func assertTaskMessageCrashInclusion(t *testing.T, batch []LaneMessageReceipt, original TaskMessageReceipt) {
	t.Helper()
	if len(batch) != 1 {
		t.Fatal(batch)
	}
	if batch[0] != original || original.Invocation != "fixed" || original.State != "invocation_received" || original.EffectiveRequirementsRevision != "2" || original.EffectiveRequirements != "effective before exit" {
		t.Fatal(batch, original)
	}
}
