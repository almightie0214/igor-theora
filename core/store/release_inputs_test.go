package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReleaseBaseAndPriorPR(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	at := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	first := startReleaseRun(t, s, ref, 1, at)
	if err := s.SetReleaseBase(ctx, first, "base"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetReleaseBase(ctx, first, ""); err == nil {
		t.Fatal("empty base accepted")
	}
	if err := s.SetReleaseBase(ctx, first+1, "base"); err == nil {
		t.Fatal("missing run accepted")
	}
	if err := s.FinishRun(ctx, first, "succeeded", "", `{"pr":7,"verdict":"changes_requested","head":"head"}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetReleaseBase(ctx, first, "changed"); err == nil {
		t.Fatal("closed run changed")
	}
	second := startReleaseRun(t, s, ref, 1, at)
	if err := s.FinishRun(ctx, second, "succeeded", "", `{"pr":8}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	current := startReleaseRun(t, s, ref, 1, at)
	got, err := s.PriorReleaseRun(ctx, current, 7)
	if err != nil || got.ID != first || got.BaseCommit != "base" {
		t.Fatalf("prior: %+v %v", got, err)
	}
	if _, err := s.PriorReleaseRun(ctx, first, 7); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("prior includes itself: %v", err)
	}
	if _, err := s.PriorReleaseRun(ctx, current, 9); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("wrong PR: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.SetReleaseBase(canceled, current, "base"); err == nil {
		t.Fatal("canceled base write accepted")
	}
	if _, err := s.PriorReleaseRun(canceled, current, 7); err == nil {
		t.Fatal("canceled lookup accepted")
	}
}
