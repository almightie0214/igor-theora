package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestIntegrationConflictReentryRejectsUnauthenticatedPrerequisites(t *testing.T) {
	for _, name := range []string{"unrelated", "analysis-to-gate", "missing-repair", "unaccepted-analysis"} {
		t.Run(name, func(t *testing.T) {
			r, c, analysis := conflictReentryFixture(t)
			err := r.store.write(context.Background(), func(tx *sql.Tx) error {
				q, _, g, _, err := integrationReentrySource(context.Background(), tx, c)
				if err != nil {
					return err
				}
				switch name {
				case "unrelated":
					g.Edges = append(g.Edges, Edge{From: "seed", To: q.Node, Kind: RequiresSuccess})
				case "analysis-to-gate":
					source, _ := developmentBinding(g, q.Node)
					for _, n := range g.Development.Nodes {
						if n.Round == source.Round && n.Stage == DevelopmentGate {
							g.Edges = append(g.Edges, Edge{From: analysis, To: n.ID, Kind: RequiresSuccess})
						}
					}
				case "missing-repair":
					_, err = tx.Exec("DELETE FROM flow_conflict_repairs")
				case "unaccepted-analysis":
					_, err = tx.Exec("UPDATE flow_nodes SET state='parked' WHERE id=?", analysis)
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
	analysisSQL(t, r, `CREATE TRIGGER fail_reentry BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE '%-reenter' BEGIN SELECT RAISE(ABORT,'injected'); END`)
	if _, err := r.ReenterIntegration(context.Background(), c); err == nil {
		t.Fatal("missing rollback")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("partial reentry")
	}
	analysisSQL(t, r, "DROP TRIGGER fail_reentry")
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
