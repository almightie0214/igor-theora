package engine

import (
	"github.com/almightie0214/igor-theora/core/store"
	"testing"
)

func stopDesign(t *testing.T, f *fixture, turn store.DesignTurn) {
	if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}
