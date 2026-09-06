package studio

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"

	_ "modernc.org/sqlite"
)

func openJournal(t *testing.T, path string) (*sql.DB, *Store) {
	t.Helper()
	p := filepath.ToSlash(path)
	if v := filepath.VolumeName(path); len(v) == 2 && v[1] == ':' {
		p = "/" + p
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p}).String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := OpenStore(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func TestJournalReopenVisibilityAndReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "studio #%.sqlite")
	db, s := openJournal(t, path)
	room, err := s.CreateRoom(ctx, "project", "create-room")
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateLane(ctx, room, "agent-a", "role-r1", "lane-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateLane(ctx, room, "agent-b", "role-r2", "lane-b")
	if err != nil {
		t.Fatal(err)
	}
	private := AppendCommand{Lane: a, Command: "private", Visibility: Private, Body: "secret"}
	first, err := s.Append(ctx, private)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := s.Append(ctx, AppendCommand{Lane: a, Command: "shared", Visibility: Shared, Body: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	again, err := s.CreateRoom(ctx, "project", "create-room")
	if err != nil || again != room {
		t.Fatalf("room replay: %v %v", again, err)
	}
	lane, err := s.CreateLane(ctx, room, "agent-b", "role-r2", "lane-b")
	if err != nil || lane != b {
		t.Fatalf("lane replay: %v %v", lane, err)
	}
	replay, err := s.Append(ctx, private)
	if err != nil || replay != first {
		t.Fatalf("append replay: %v %v", replay, err)
	}
	private.Body = "changed"
	if _, err = s.Append(ctx, private); err == nil {
		t.Fatal("accepted changed replay")
	}
	assertJournalPages(t, s, a, b, first, shared)
}

func assertJournalPages(t *testing.T, s *Store, a, b LaneRef, first, shared Entry) {
	t.Helper()
	ctx := context.Background()
	page, err := s.Query(ctx, JournalQuery{Lane: b, Limit: 10})
	if err != nil || !reflect.DeepEqual(page, []Entry{shared}) {
		t.Fatalf("private leak: %+v %v", page, err)
	}
	page, err = s.Query(ctx, JournalQuery{Lane: a, Limit: 1})
	if err != nil || !reflect.DeepEqual(page, []Entry{first}) {
		t.Fatalf("first page: %+v %v", page, err)
	}
	page, err = s.Query(ctx, JournalQuery{Lane: a, After: first.Sequence, Limit: 1})
	if err != nil || !reflect.DeepEqual(page, []Entry{shared}) {
		t.Fatalf("next page: %+v %v", page, err)
	}
}
