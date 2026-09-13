package flow

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestPrerequisiteAtomicBoundaries(t *testing.T) {
	for _, phase := range []string{"block", "analysis", "apply", "release"} {
		t.Run(phase, func(t *testing.T) { testPrerequisiteBoundary(t, phase) })
	}
}

func TestPrerequisiteConcurrentApplication(t *testing.T) {
	r, blocked := prerequisiteBlocked(t)
	command := acceptPrerequisiteDesign(t, r, blocked)
	var group sync.WaitGroup
	receipts := make(chan PrerequisiteReceipt, 8)
	failures := make(chan error, 8)
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			receipt, err := r.ApplyPrerequisite(context.Background(), command)
			if err != nil {
				failures <- err
				return
			}
			receipts <- receipt
		}()
	}
	group.Wait()
	close(receipts)
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	var first PrerequisiteReceipt
	for receipt := range receipts {
		if first.Source == "" {
			first = receipt
		}
		if receipt != first {
			t.Fatal("different original results", receipt, first)
		}
	}
	var count int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_nodes WHERE project=? AND id=?`, command.Project, first.Node).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate C", count, err)
	}
}

func TestPrerequisitePreservesUnrelatedRunningWork(t *testing.T) {
	b := prerequisiteBundle()
	g := &b.Tasks[0].Graph
	g.Nodes = append(g.Nodes, Node{ID: "z-sibling", Key: "z-sibling", ExecutorKey: "sibling", Policy: g.Nodes[0].Policy, Outcomes: []string{"done"}, Inputs: []Port{developmentPort("specification", "task_specification")}})
	g.Edges = append(g.Edges, Edge{From: "seed", To: "z-sibling", Kind: Consumes, Input: "specification", Output: "specification"})
	g.Edges = append(g.Edges, Edge{From: "z-sibling", To: NodeID(DevelopmentPublish), Kind: RequiresSuccess})
	r, blocked := prerequisiteBlockedBundle(t, b)
	ctx := context.Background()
	sibling, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling"})
	if err != nil || sibling.Request == nil || sibling.Request.Node != "z-sibling" {
		t.Fatal(sibling, err)
	}
	command := acceptPrerequisiteDesign(t, r, blocked)
	if _, err = r.ApplyPrerequisite(ctx, command); err != nil {
		t.Fatal("unrelated work blocked insertion", err)
	}
	result := successResult(*sibling.Request)
	result.CommandID, result.ResultID = "sibling-result", "sibling-result"
	result.Outcome, result.Outputs = "done", nil
	if _, err = r.Settle(ctx, result); err != nil {
		t.Fatal("unrelated original claim lost", err)
	}
}

func testPrerequisiteBoundary(t *testing.T, phase string) {
	t.Helper()
	ctx := context.Background()
	r, c := prerequisiteBlocked(t)
	var command PrerequisiteCommand
	if phase == "analysis" {
		if _, err := r.Settle(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if phase == "apply" || phase == "release" {
		command = acceptPrerequisiteDesign(t, r, c)
	}
	if phase == "release" {
		if _, err := r.ApplyPrerequisite(ctx, command); err != nil {
			t.Fatal(err)
		}
	}
	statements := map[string]string{
		"block":    "CREATE TRIGGER abort_checkpoint BEFORE INSERT ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'block checkpoint failure'); END",
		"analysis": "CREATE TRIGGER abort_checkpoint BEFORE UPDATE OF analysis ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'analysis checkpoint failure'); END",
		"apply":    "CREATE TRIGGER abort_checkpoint BEFORE UPDATE OF applied ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'apply checkpoint failure'); END",
		"release":  "CREATE TRIGGER abort_checkpoint BEFORE UPDATE OF released ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'release checkpoint failure'); END",
	}
	if _, err := r.store.db.Exec(statements[phase]); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	invoke := func(owner Root) error {
		switch phase {
		case "block":
			_, err := owner.Settle(ctx, c)
			return err
		case "analysis":
			_, err := owner.RequestPrerequisiteAnalysis(ctx, PrerequisiteRequest{Project: c.Project, Source: c.RunID, CommandID: "analysis"})
			return err
		case "apply":
			_, err := owner.ApplyPrerequisite(ctx, command)
			return err
		default:
			_, err := owner.ReleasePrerequisite(ctx, PrerequisiteRequest{Project: c.Project, Source: c.RunID, CommandID: "release"})
			return err
		}
	}
	if err := invoke(r); err == nil {
		t.Fatal("injected persistence failure was hidden")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("partial graph/result/receipt escaped transaction")
	}
	// A running B remains claim-owned after a failed block. Reopen intentionally
	// changes its epoch; the original owner retries block before the reopen below.
	if _, err := r.store.db.Exec("DROP TRIGGER abort_checkpoint"); err != nil {
		t.Fatal(err)
	}
	if phase != "block" {
		r = reopenPrerequisite(t, r)
	}
	if err := invoke(r); err != nil {
		t.Fatal(err)
	}
	r = reopenPrerequisite(t, r)
	if err := invoke(r); err != nil {
		t.Fatal("response-loss replay", err)
	}
}

func TestPrerequisiteAdmissionFences(t *testing.T) {
	for _, kind := range []string{"cycle", "input", "output", "role", "source", "revision", "unknown-effect", "running-descendant", "scope"} {
		t.Run(kind, func(t *testing.T) {
			r, c := prerequisiteBlocked(t)
			command := acceptPrerequisiteDesignWith(t, r, c, func(d *PrerequisiteDesign) { invalidPrerequisiteDesign(kind, d) })
			before := developmentCounts(t, r)
			switch kind {
			case "source":
				command.Source = "other"
			case "unknown-effect":
				_, err := r.store.db.Exec(`UPDATE flow_runs SET result=json_set(result,'$.EffectState','unknown') WHERE id=?`, c.RunID)
				if err != nil {
					t.Fatal(err)
				}
			case "running-descendant":
				_, err := r.store.db.Exec(`UPDATE flow_nodes SET state='running' WHERE id=?`, NodeID(DevelopmentPrepare))
				if err != nil {
					t.Fatal(err)
				}
			case "scope":
				_, err := r.store.db.Exec(`UPDATE flow_execution_scopes SET approval=json_set(approval,'$.Members',json('[]'))`)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.ApplyPrerequisite(context.Background(), command); err == nil {
				t.Fatal("unsafe edit admitted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("rejected edit wrote state")
			}
		})
	}
}

func invalidPrerequisiteDesign(kind string, d *PrerequisiteDesign) {
	switch kind {
	case "cycle":
		d.After = "B"
	case "input":
		d.Input = "unknown"
	case "output":
		d.Output = "unknown"
	case "role":
		d.Role = "reviewer"
	case "revision":
		d.ExpectedRevision.Revision++
	}
}

func TestPrerequisiteBlockRejectsFalseSettlement(t *testing.T) {
	for _, kind := range []string{"success", "unknown", "checkpoint"} {
		t.Run(kind, func(t *testing.T) {
			r, c := prerequisiteBlocked(t)
			switch kind {
			case "success":
				c.Class = "success"
			case "unknown":
				c.EffectState = "unknown"
			case "checkpoint":
				c.Checkpoint = nil
			}
			if _, err := r.Settle(context.Background(), c); !errors.Is(err, ErrPrerequisite) {
				t.Fatal(err)
			}
			items, err := r.QueryPrerequisites(context.Background(), c.Project)
			if err != nil || len(items) != 0 {
				t.Fatal("false completed block", items, err)
			}
		})
	}
}
