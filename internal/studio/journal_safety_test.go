package studio

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestJournalRejectsInvalidScopeAndBounds(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "studio.sqlite"))
	room, err := s.CreateRoom(ctx, "p", "room")
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.CreateLane(ctx, room, "a", "r1", "lane")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateRoom(ctx, "p", "other")
	if err != nil {
		t.Fatal(err)
	}
	otherLane, err := s.CreateLane(ctx, other, "a", "r1", "lane")
	if err != nil {
		t.Fatal(err)
	}
	c := AppendCommand{Lane: lane, Command: "event", Visibility: Shared, Body: "visible"}
	if _, err = s.Append(ctx, c); err != nil {
		t.Fatal(err)
	}
	page, err := s.Query(ctx, JournalQuery{Lane: otherLane, Limit: 1})
	if err != nil || len(page) != 0 {
		t.Fatalf("cross Room leak: %v %v", page, err)
	}
	wrongProject := lane
	wrongProject.Room.Project = "other"
	wrongRoom := lane
	wrongRoom.Room = other
	wrongAgent := lane
	wrongAgent.Agent = "b"
	wrongRole := lane
	wrongRole.RoleRevision = "r2"
	missing := lane
	missing.ID = "missing"
	for _, bad := range []LaneRef{wrongProject, wrongRoom, wrongAgent, wrongRole, missing} {
		if _, err = s.Query(ctx, JournalQuery{Lane: bad, Limit: 1}); err == nil {
			t.Fatal("query accepted invalid scope")
		}
		c.Lane = bad
		if _, err = s.Append(ctx, c); err == nil {
			t.Fatal("append accepted invalid scope")
		}
	}
	assertJournalBounds(t, s, lane)
	assertJournalImmutability(t, db, s, lane)
}

func assertJournalBounds(t *testing.T, s *Store, lane LaneRef) {
	t.Helper()
	ctx := context.Background()
	var err error
	c := AppendCommand{Lane: lane, Command: "invalid", Visibility: Shared}
	for _, body := range []string{"", strings.Repeat("x", MaxEntryBytes+1), string([]byte{0xff})} {
		c.Body = body
		if _, err = s.Append(ctx, c); err == nil {
			t.Fatal("accepted invalid body")
		}
	}
	c.Body = "visible"
	c.Visibility = ""
	if _, err = s.Append(ctx, c); err == nil {
		t.Fatal("implicit visibility")
	}
	for _, q := range []JournalQuery{{Lane: lane, Limit: 0}, {Lane: lane, Limit: MaxQueryEntries + 1}, {Lane: lane, Limit: 1, After: -1}} {
		if _, err = s.Query(ctx, q); err == nil {
			t.Fatal("accepted invalid bounds")
		}
	}
}

func assertJournalImmutability(t *testing.T, db *sql.DB, s *Store, lane LaneRef) {
	t.Helper()
	ctx := context.Background()
	var err error
	room := lane.Room
	for _, table := range []string{"studio_rooms", "studio_lanes", "studio_journal"} {
		if _, err = db.Exec("DELETE FROM " + table); err == nil {
			t.Fatal("delete accepted", table)
		}
	}
	if _, err = db.Exec("UPDATE studio_journal SET body='overwrite'"); err == nil {
		t.Fatal("update accepted")
	}
	if _, err = s.CreateLane(ctx, room, "a", "r2", "lane"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	s.Shutdown()
	if _, err = s.Query(ctx, JournalQuery{Lane: lane, Limit: 1}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err = db.Ping(); err != nil {
		t.Fatal("closed borrowed DB", err)
	}
}

func TestJournalConcurrentReplay(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "concurrent.sqlite"))
	room, err := s.CreateRoom(ctx, "p", "room")
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.CreateLane(ctx, room, "a", "r1", "lane")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan Entry, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entry, e := s.Append(ctx, AppendCommand{Lane: lane, Command: "same", Visibility: Private, Body: "once"})
			if e != nil {
				t.Error(e)
				return
			}
			results <- entry
		}()
	}
	wg.Wait()
	close(results)
	for entry := range results {
		if entry.Sequence != 1 {
			t.Fatal(entry)
		}
	}
	page, err := s.Query(ctx, JournalQuery{Lane: lane, Limit: 10})
	if err != nil || len(page) != 1 {
		t.Fatalf("duplicate: %v %v", page, err)
	}
}

func TestJournalSchemaAdmission(t *testing.T) {
	ctx := context.Background()
	if _, err := OpenStore(ctx, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	db, _ := openJournal(t, filepath.Join(t.TempDir(), "schema.sqlite"))
	if _, err := db.Exec("ALTER TABLE studio_rooms ADD COLUMN unexpected TEXT"); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(ctx, db); err == nil {
		t.Fatal("accepted unknown schema")
	}
}
