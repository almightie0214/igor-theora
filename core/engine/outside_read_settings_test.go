package engine

import (
	"context"
	"testing"
)

func TestOutsideReadSettingsReload(t *testing.T) {
	t.Run("reload preserves stage snapshot", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		f.e.deps.OutsideReadOff = true
		a := f.e.newAttempt(f.task("T-1"), nil)
		before := f.e.settings()
		if !before.OutsideReadOff {
			t.Fatal("initial outside-read setting lost")
		}
		after := before
		after.OutsideReadOff = false
		f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { return after, 1, nil }
		f.e.reloadSettings(f.ctx)
		for _, role := range []string{"implementer", "reviewer", "advisor", "cause", "librarian"} {
			old := f.e.roleSpec(f.ctx, a, role, before)
			current := f.e.roleSpec(f.ctx, a, role, f.e.settings())
			if !old.OutsideReadOff || current.OutsideReadOff {
				t.Fatalf("%s: previous=%t current=%t", role, old.OutsideReadOff, current.OutsideReadOff)
			}
		}
		after.OutsideReadOff = true
		f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { return after, 2, nil }
		f.e.reloadSettings(f.ctx)
		if !f.e.roleSpec(f.ctx, a, "implementer", f.e.settings()).OutsideReadOff {
			t.Fatal("enabling outside-read boundary on reload lost")
		}
	}))
}
