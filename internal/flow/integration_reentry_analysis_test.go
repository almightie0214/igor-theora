package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestIntegrationConflictReentryRejectsUnauthenticatedPrerequisites(t *testing.T) {
	for _, name := range []string{"unrelated", "analysis-to-gate", "missing-decision", "unaccepted-analysis"} {
		t.Run(name, func(t *testing.T) {
			r, c, analysis := conflictReentryFixture(t)
			err := r.store.write(context.Background(), func(tx *sql.Tx) error {
				q, _, g, _, err := integrationReentrySource(context.Background(), tx, &r.store.runtime, c)
				if err != nil {
					return err
				}
				switch name {
				case "unrelated":
					g.Requirements = append(g.Requirements, WorkDependency{From: "seed", To: q.WorkUnit, Kind: RequiresSuccess})
				case "analysis-to-gate":
					source, _ := developmentBinding(g, q.WorkUnit)
					for _, n := range g.Development.Units {
						if n.Round == source.Round && n.Stage == DevelopmentGate {
							g.Requirements = append(g.Requirements, WorkDependency{From: analysis, To: n.ID, Kind: RequiresSuccess})
						}
					}
				case "missing-decision":
					_, err = tx.Exec("UPDATE flow_investigations SET decision=NULL WHERE project=?", q.Project)
				case "unaccepted-analysis":
					_, err = tx.Exec("UPDATE flow_work_progress SET state='parked' WHERE id=?", analysis)
				}
				if err != nil {
					return err
				}
				_, err = integrationReentryPrerequisites(context.Background(), tx, q, g)
				return err
			})
			if !errors.Is(err, ErrDevelopmentExpansion) && !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("untrusted prerequisite accepted", err)
			}
		})
	}
}

func TestIntegrationConflictReentryRollbackAndReplay(t *testing.T) {
	r, c, _ := conflictReentryFixture(t)
	before := developmentCounts(t, r)
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_reentry BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE '%-reenter' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReenterIntegration(context.Background(), c); err == nil {
		t.Fatal("missing rollback")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("partial reentry")
	}
	if _, err := r.store.db.Exec("DROP TRIGGER fail_reentry"); err != nil {
		t.Fatal(err)
	}
	first, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.ReenterIntegration(context.Background(), c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal(replay, err)
	}
}
