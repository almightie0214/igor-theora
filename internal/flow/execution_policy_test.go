package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func policyValue(v uint64) *uint64 { return &v }

func policyFixture() (ExecutionPolicyCaller, UpdateExecutionPolicyCommand) {
	limits := ExecutionLimits{Concurrency: 2, Budget: ExecutionBudget{InputTokens: policyValue(100)}}
	caller := ExecutionPolicyCaller{Project: "project", Principal: "operator", Operator: true, AuthorityRevision: "crew/project/1", CrewCeiling: limits, ProjectCeiling: limits}
	command := UpdateExecutionPolicyCommand{Project: "project", CommandID: "policy", Limits: ExecutionLimits{Concurrency: 2, Budget: ExecutionBudget{InputTokens: policyValue(50)}}, Reason: "approved execution allowance"}
	return caller, command
}

func TestExecutionPolicyReplayAndCAS(t *testing.T) {
	r, _ := previewFixture(t)
	ctx := context.Background()
	caller, c := policyFixture()
	first, err := r.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	again, err := r.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal(again, err)
	}
	changed := c
	changed.Limits.Concurrency = 1
	if _, err = r.UpdateExecutionPolicy(ctx, caller, changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	changed.CommandID = "stale"
	if _, err = r.UpdateExecutionPolicy(ctx, caller, changed); !errors.Is(err, ErrExecutionPolicyStale) {
		t.Fatal(err)
	}
	changed.ExpectedRevision = 1
	second, err := r.UpdateExecutionPolicy(ctx, caller, changed)
	if err != nil || second.Revision != 2 {
		t.Fatal(second, err)
	}
	active, err := r.QueryExecutionPolicy(ctx, caller, c.Project, 0)
	if err != nil || !reflect.DeepEqual(active, second) {
		t.Fatal(active, err)
	}
	historical, err := r.QueryExecutionPolicy(ctx, caller, c.Project, 1)
	if err != nil || !reflect.DeepEqual(historical, first) {
		t.Fatal(historical, err)
	}
	again, err = r.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal(again, err)
	}
}

func TestExecutionPolicyBudgetDimensions(t *testing.T) {
	for dimension := range 6 {
		ceiling := ExecutionLimits{Concurrency: 1}
		limits := ceiling
		fields := []**uint64{&ceiling.Budget.MaxSteps, &ceiling.Budget.InputTokens, &ceiling.Budget.OutputTokens, &ceiling.Budget.ReasoningTokens, &ceiling.Budget.CostMicros, &ceiling.Budget.WallMilliseconds}
		requested := []**uint64{&limits.Budget.MaxSteps, &limits.Budget.InputTokens, &limits.Budget.OutputTokens, &limits.Budget.ReasoningTokens, &limits.Budget.CostMicros, &limits.Budget.WallMilliseconds}
		*fields[dimension] = policyValue(0)
		if err := validateExecutionLimits(limits, ceiling); err == nil {
			t.Fatal("unset escaped zero ceiling", dimension)
		}
		*requested[dimension] = policyValue(0)
		if err := validateExecutionLimits(limits, ceiling); err != nil {
			t.Fatal("explicit zero rejected", dimension, err)
		}
		*requested[dimension] = policyValue(1)
		if err := validateExecutionLimits(limits, ceiling); err == nil {
			t.Fatal("positive allowance escaped zero ceiling", dimension)
		}
	}
}

func TestExecutionPolicyReceiptDetachedFromInputs(t *testing.T) {
	for _, mutateInputs := range []bool{true, false} {
		t.Run(map[bool]string{true: "input mutation", false: "receipt mutation"}[mutateInputs], func(t *testing.T) {
			r, _ := previewFixture(t)
			ctx := context.Background()
			caller, c := policyFixture()
			// Deliberately alias every dimension and all three limits, including
			// explicit zero. Each approved pointer must be detached independently.
			value := uint64(0)
			budget := ExecutionBudget{&value, &value, &value, &value, &value, &value}
			c.Limits.Budget = budget
			caller.CrewCeiling.Budget, caller.ProjectCeiling.Budget = budget, budget
			first, err := r.UpdateExecutionPolicy(ctx, caller, c)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := r.QueryExecutionPolicy(ctx, caller, c.Project, first.Revision)
			if err != nil {
				t.Fatal(err)
			}
			if mutateInputs {
				value = 99
				if !reflect.DeepEqual(first, stored) {
					t.Fatal("input mutation changed approval snapshot or digest")
				}
				return
			}
			assertPolicyReceiptPointersIndependent(t, first)
			if value != 0 {
				t.Fatal("receipt mutation changed command or authority ceiling")
			}
			replay, err := r.UpdateExecutionPolicy(ctx, caller, c)
			if err != nil || !reflect.DeepEqual(replay, stored) {
				t.Fatal("receipt mutation changed replay", replay, err)
			}
		})
	}
}

func assertPolicyReceiptPointersIndependent(t *testing.T, receipt ExecutionPolicyReceipt) {
	t.Helper()
	for _, limits := range []ExecutionLimits{receipt.Limits, receipt.CrewCeiling, receipt.ProjectCeiling} {
		for _, value := range limits.Budget.values() {
			if *value != 0 {
				t.Fatal("approved limits share budget pointers")
			}
			*value = 99
		}
	}
}

func TestExecutionPolicyAuthorityAndLimits(t *testing.T) {
	for _, kind := range []string{"operator", "project", "principal", "authority", "crew", "project ceiling", "unset exceeds", "budget", "concurrency", "reason", "utf8"} {
		t.Run(kind, func(t *testing.T) {
			r, _ := previewFixture(t)
			caller, c := policyFixture()
			switch kind {
			case "operator":
				caller.Operator = false
			case "project":
				caller.Project = "other"
			case "principal":
				caller.Principal = ""
			case "authority":
				caller.AuthorityRevision = ""
			case "crew":
				caller.CrewCeiling.Concurrency = 1
			case "project ceiling":
				caller.ProjectCeiling.Budget.InputTokens = policyValue(10)
			case "unset exceeds":
				c.Limits.Budget.InputTokens = nil
			case "budget":
				c.Limits.Budget.InputTokens = policyValue(101)
			case "concurrency":
				c.Limits.Concurrency = 0
			case "reason":
				c.Reason = ""
			case "utf8":
				c.Reason = "\xff"
			}
			before := queryCounts(t, r)
			if _, err := r.UpdateExecutionPolicy(context.Background(), caller, c); err == nil {
				t.Fatal("invalid policy accepted")
			}
			if after := queryCounts(t, r); before != after {
				t.Fatal("rejection wrote evidence", before, after)
			}
		})
	}
}
