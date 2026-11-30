package main

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Every project shares one model-list fetch per provider, failures included.
func TestSettingsCatalogShared(t *testing.T) {
	calls := 0
	r := newSettingsReader(discardLogger(), func(context.Context, string) (*codex.Client, error) {
		calls++
		return nil, errors.New("no account")
	})
	for range 3 {
		if _, err := r.liveWindows(context.Background())("claude"); err == nil {
			t.Fatal("lost fetch error")
		}
	}
	if calls != 1 {
		t.Fatalf("fetches = %d, want 1", calls)
	}
}
