package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
)

func TestConflictRepairDigestAndInitialMaterial(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	c.Digest[0]++
	if _, err := r.ApplyConflictRepair(context.Background(), c); err == nil {
		t.Fatal("trusted supplied digest")
	}
	c = sealRepair(c)
	c.CommandID = "foreign-command"
	if _, err := r.ApplyConflictRepair(context.Background(), c); err == nil {
		t.Fatal("trusted supplied command identity")
	}
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	b.Tasks[0].Graph.Nodes[0].ConflictRepair = &ConflictRepairMaterial{Command: c}
	if err := validateDevelopmentInitial(b); err == nil {
		t.Fatal("initial publication forged repair material")
	}
}

func TestConflictRepairEffectsRemainFenced(t *testing.T) {
	for _, fault := range []string{"effect", "active", "intent", "reservation"} {
		t.Run(fault, func(t *testing.T) {
			r, c := repairFixture(t, ConflictReprepare)
			injectAnalysisFault(t, r, &RequestConflictAnalysisCommand{}, fault)
			before := developmentCounts(t, r)
			if _, err := r.ApplyConflictRepair(context.Background(), c); err == nil {
				t.Fatal("effect branch replaced")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("effect branch mutated")
			}
		})
	}
}

func TestConflictRepairClaimRechecksEffects(t *testing.T) {
	r, c := repairFixture(t, ConflictIsolatedFixer)
	c = repairAssignment(t, r, c)
	ctx := context.Background()
	if _, err := r.ApplyConflictRepair(ctx, c); err != nil {
		t.Fatal(err)
	}
	injectAnalysisFault(t, r, &RequestConflictAnalysisCommand{}, "intent")
	claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "effect-repair-claim"})
	if err != nil || claim.Request != nil {
		t.Fatal("effect boundary bypassed", claim, err)
	}
}

func TestConflictRepairAssignmentFences(t *testing.T) {
	for _, field := range []string{"mode", "producer", "digest", "scope", "source", "previous", "moved-head"} {
		t.Run(field, func(t *testing.T) {
			r, c := repairFixture(t, ConflictOriginalImplementer)
			c = repairAssignment(t, r, c)
			a := c.Assignment
			switch field {
			case "moved-head":
				c.ExpectedHead = "dddddddddddddddddddddddddddddddddddddddd"
			case "mode":
				a.Mode = IsolatedFixer
			case "producer":
				a.Lineage.FinalizationNodeRun = "foreign"
			case "digest":
				a.Lineage.ImplementationDigest[0]++
			case "scope":
				a.Lineage.Task = "foreign"
			case "source":
				a.Lineage.SourceRun = "foreign"
			case "previous":
				a.Lineage.PreviousRun = c.AnalysisRun
			}
			if _, err := r.ApplyConflictRepair(context.Background(), sealRepair(c)); err == nil {
				t.Fatal("forged assignment")
			}
		})
	}
}

func TestConflictRepairPolicyBudgetAndRound(t *testing.T) {
	for _, fault := range []string{"missing", "denied", "budget", "round"} {
		t.Run(fault, func(t *testing.T) {
			r, c := repairFixture(t, ConflictReprepare)
			ctx := context.Background()
			err := r.store.write(ctx, func(tx *sql.Tx) error {
				b, g, s, err := loadDevelopmentSnapshot(ctx, tx, ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task}, 8)
				if err != nil {
					return err
				}
				switch fault {
				case "missing":
					g.Development.ConflictRepair = nil
				case "denied":
					g.Development.ConflictRepair.Allowed = []ConflictRepairAction{ConflictIsolatedFixer}
				case "budget":
					g.Development.ConflictRepair.MaxRepairs = 0
				case "round":
					ns, err := readRepairSourceForTest(ctx, tx, c)
					if err != nil {
						return err
					}
					s.Template.MaxRounds = 1
					_, _, err = buildConflictRepair(b, g, s, "analysis", ConflictRepairMaterial{Command: c, Source: ns})
					return err
				}
				return validateRepairPolicy(ctx, tx, c, g)
			})
			if err == nil {
				t.Fatal("unsafe policy admitted")
			}
		})
	}
}

func readRepairSourceForTest(ctx context.Context, tx *sql.Tx, c ConflictRepairCommand) (IntegrationConflictNotification, error) {
	var raw []byte
	var n IntegrationConflictNotification
	err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_integration_conflicts WHERE identity=?", c.Notification).Scan(&raw)
	if err != nil {
		return n, err
	}
	err = json.Unmarshal(raw, &n)
	return n, err
}

func TestConflictRepairParkPreservesBranchAndEffects(t *testing.T) {
	for _, action := range []ConflictRepairAction{ConflictPark, ConflictUserDecision} {
		t.Run(string(action), func(t *testing.T) {
			r, c := repairFixture(t, action)
			injectAnalysisFault(t, r, &RequestConflictAnalysisCommand{}, "intent")
			ctx := context.Background()
			before, err := r.QueryBundle(ctx, c.Project, c.Goal, 0)
			if err != nil {
				t.Fatal(err)
			}
			out, err := r.ApplyConflictRepair(ctx, c)
			if err != nil || len(out.Nodes) != 0 {
				t.Fatal(out, err)
			}
			after, err := r.QueryBundle(ctx, c.Project, c.Goal, 0)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("park changed graph", err)
			}
			var reserved bool
			if err := r.store.db.QueryRow("SELECT reserved FROM flow_integration_queue").Scan(&reserved); err != nil || !reserved {
				t.Fatal("park released effects", err)
			}
		})
	}
}
