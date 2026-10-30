package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttemptMode(t *testing.T) {
	t.Run("default and concurrent old Open", checkAttemptModeOpen)
	t.Run("installation rollback", checkAttemptModeRollback)
	t.Run("read only does not install", checkAttemptModeReadOnly)
	t.Run("invalid values", checkAttemptModeInvalid)
	t.Run("activation writer serialization", checkAttemptModeWriter)
	t.Run("activation rollback", checkAttemptModeActivationRollback)
	t.Run("activation rereads under lock", checkAttemptModeReread)
	t.Run("activation read failure", checkAttemptModeReadFailure)
}

func checkAttemptModeOpen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "attempt.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if active, err := s.AttemptChoicesActive(ctx); err != nil || active {
		t.Fatal(active, err)
	}
	if _, err := s.db.Exec(`ALTER TABLE run_control DROP COLUMN attempt_choices_active`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	start, done := make(chan struct{}), make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			s, err := Open(path)
			if err == nil {
				err = s.Close()
			}
			done <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if active, err := s.AttemptChoicesActive(ctx); err != nil || active {
		t.Fatal(active, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	checkAttemptModeStored(t, path)
}

func checkAttemptModeStored(t *testing.T, path string) {
	ctx := context.Background()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateAttemptChoices(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_attempt_activation BEFORE UPDATE OF attempt_choices_active ON run_control BEGIN SELECT RAISE(ABORT,'repeated activation write'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateAttemptChoices(ctx); err != nil {
		t.Fatal("active call attempted a write", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if active, err := s.AttemptChoicesActive(ctx); err != nil || !active {
		t.Fatal(active, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_attempt_activation`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE run_control SET attempt_choices_active=2`); err == nil {
		t.Fatal("invalid activation accepted")
	}
}

func checkAttemptModeRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := addTasks(t, s)
	run := actionRun(t, s, ref, "implement", "")
	for _, query := range []string{
		`ALTER TABLE run_control DROP COLUMN attempt_choices_active`,
		`DROP TRIGGER task_inputs_add`,
		`CREATE TRIGGER deny_attempt_input BEFORE INSERT ON task_inputs BEGIN SELECT RAISE(ABORT,'input install failed'); END`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	inputEvent(t, s.db, run, "pending before installation")
	opened, err := Open(path)
	if opened != nil {
		opened.Close()
	}
	if err == nil {
		t.Fatal("Open ignored installation failure")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM pragma_table_info('run_control') WHERE name='attempt_choices_active'`, 0)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	if _, err := s.db.Exec(`DROP TRIGGER deny_attempt_input`); err != nil {
		t.Fatal(err)
	}
	opened, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if active, err := opened.AttemptChoicesActive(context.Background()); err != nil || active {
		t.Fatal(active, err)
	}
}

func checkAttemptModeReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE run_control DROP COLUMN attempt_choices_active`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.AttemptChoicesActive(context.Background()); err == nil {
		t.Fatal("missing mode read as inactive")
	}
	inputCount(t, r.db, `SELECT COUNT(*) FROM pragma_table_info('run_control') WHERE name='attempt_choices_active'`, 0)
}

func checkAttemptModeWriter(t *testing.T) {
	s, path := newExecutionStore(t)
	other := writerWaitDB(t, path)
	attempted := false
	var collision error
	wrapWriterWait(t, s, path, nil, func() {
		attempted = true
		_, collision = other.Exec(`UPDATE run_control SET auto_start=1 WHERE id=1`)
	})
	if err := s.ActivateAttemptChoices(context.Background()); err != nil {
		t.Fatal(err)
	}
	var coded interface{ Code() int }
	if !attempted || !errors.As(collision, &coded) || coded.Code()&255 != 5 {
		t.Fatalf("activation did not own writer lock: %t %v", attempted, collision)
	}
	inputCount(t, other, `SELECT attempt_choices_active FROM run_control`, 1)
	inputCount(t, other, `SELECT auto_start FROM run_control`, 0)
	if _, err := other.Exec(`UPDATE run_control SET auto_start=1 WHERE id=1`); err != nil {
		t.Fatal("activation kept writer lock", err)
	}
}

func checkAttemptModeActivationRollback(t *testing.T) {
	s, path := newExecutionStore(t)
	other := writerWaitDB(t, path)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_attempt_activation AFTER UPDATE OF attempt_choices_active ON run_control BEGIN UPDATE run_control SET auto_start=1 WHERE id=1; SELECT RAISE(FAIL,'activation failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateAttemptChoices(context.Background()); err == nil || !strings.Contains(err.Error(), "activation failed") {
		t.Fatal("activation failure lost", err)
	}
	inputCount(t, other, `SELECT attempt_choices_active FROM run_control`, 0)
	inputCount(t, other, `SELECT auto_start FROM run_control`, 0)
	if _, err := s.db.Exec(`DROP TRIGGER reject_attempt_activation`); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateAttemptChoices(context.Background()); err != nil {
		t.Fatal(err)
	}
	inputCount(t, other, `SELECT attempt_choices_active FROM run_control`, 1)
}

func checkAttemptModeReread(t *testing.T) {
	s, path := newExecutionStore(t)
	other := writerWaitDB(t, path)
	var writeErr error
	wrapWriterWait(t, s, path, func() {
		_, writeErr = other.Exec(`UPDATE run_control SET attempt_choices_active=1 WHERE id=1; CREATE TRIGGER reject_attempt_activation BEFORE UPDATE OF attempt_choices_active ON run_control BEGIN SELECT RAISE(ABORT,'stale activation write'); END`)
	}, nil)
	if err := s.ActivateAttemptChoices(context.Background()); err != nil {
		t.Fatal(err)
	}
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	inputCount(t, other, `SELECT attempt_choices_active FROM run_control`, 1)
}

func checkAttemptModeReadFailure(t *testing.T) {
	for _, query := range []string{`DELETE FROM run_control`, `ALTER TABLE run_control DROP COLUMN attempt_choices_active`} {
		t.Run(query, func(t *testing.T) {
			s, path := newExecutionStore(t)
			other := writerWaitDB(t, path)
			if _, err := s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			if err := s.ActivateAttemptChoices(context.Background()); err == nil {
				t.Fatal("missing activation accepted")
			}
			if _, err := other.Exec(`UPDATE run_control SET auto_start=1 WHERE id=1`); err != nil {
				t.Fatal("read failure kept writer lock", err)
			}
		})
	}
}

func checkAttemptModeInvalid(t *testing.T) {
	for _, value := range []string{"2", "NULL", "'wrong'", "0.5"} {
		t.Run(value, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "invalid.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			for _, query := range []string{`ALTER TABLE run_control DROP COLUMN attempt_choices_active`, `ALTER TABLE run_control ADD COLUMN attempt_choices_active`, `UPDATE run_control SET attempt_choices_active=` + value} {
				if _, err := s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.AttemptChoicesActive(context.Background()); err == nil {
				t.Fatal("invalid mode read as inactive")
			}
			if err := s.ActivateAttemptChoices(context.Background()); err == nil {
				t.Fatal("invalid mode activated")
			}
			opened, err := Open(path)
			if opened != nil {
				opened.Close()
			}
			if err == nil {
				t.Fatal("Open accepted invalid mode")
			}
		})
	}
}
