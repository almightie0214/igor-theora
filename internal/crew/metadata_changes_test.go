package crew

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestMetadataChangesPublishQueryReplayAndRollback(t *testing.T) {
	_, s := openTestStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	r := Root{store: s}
	changed, cancel, err := r.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	command := PublishCommand{Project: "p", Command: "publish", Registry: Registry{Roles: DefaultRoles()}}
	if _, err := r.Publish(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	if _, err := r.QueryCurrent(t.Context(), "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Publish(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
	sentinel := errors.New("rollback")
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		command.Command, command.ExpectedRevision = "rollback", 1
		if _, err := tx.Exec("INSERT INTO crew_revisions SELECT project,revision+1,digest,content FROM crew_revisions"); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
	cancel()
	cancel()
	if _, err := r.Publish(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
}

func metadataSignal(t *testing.T, changed <-chan struct{}, want bool) {
	t.Helper()
	select {
	case <-changed:
		if !want {
			t.Fatal("unexpected metadata notification")
		}
	default:
		if want {
			t.Fatal("missing committed metadata notification")
		}
	}
}
