package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestRotationPolicyRevision(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rotation.sqlite")
	db, s := openJournal(t, path)
	admin := PolicyCaller{Principal: "operator", Administrator: true}
	c := RotationCommand{Command: "publish", Provider: "openai", Mode: RotationSequential}
	if _, err := s.PublishRotation(ctx, PolicyCaller{}, c); !errors.Is(err, ErrPolicyAuthority) {
		t.Fatalf("authority: %v", err)
	}
	first, err := s.PublishRotation(ctx, admin, c)
	if err != nil || first.Revision != 1 {
		t.Fatalf("publish: %+v %v", first, err)
	}
	replay, err := s.PublishRotation(ctx, admin, c)
	if err != nil || replay != first {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	c.Command = "update"
	c.ExpectedRevision = 1
	c.Mode = RotationContinuity
	if _, err = s.PublishRotation(ctx, admin, c); err != nil {
		t.Fatal(err)
	}
	c.Command = "stale"
	if _, err = s.PublishRotation(ctx, admin, c); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale: %v", err)
	}
	db.Close()
	_, s = openJournal(t, path)
	got, err := s.Rotation(ctx, admin, "openai", 1)
	if err != nil || got != first {
		t.Fatalf("pinned reopen: %+v %v", got, err)
	}
	latest, err := s.Rotation(ctx, admin, "openai", 0)
	if err != nil || latest.Revision != 2 {
		t.Fatalf("latest: %+v %v", latest, err)
	}
}
