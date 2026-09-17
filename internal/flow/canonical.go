package flow

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
)

// canonicalJSON v1 uses Go's typed JSON field order, decimal integers, escaped
// strings and no whitespace. Only the closed, JSON-safe Flow value types enter
// here (no maps, floating point, custom marshalers or timestamps).
func canonicalJSON[T any](v T) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func sortValues[T any](values []T) []T {
	result := append([]T{}, values...)
	slices.SortFunc(result, func(a, b T) int {
		return slices.Compare(canonicalJSON(a), canonicalJSON(b))
	})
	return result
}

// canonicalBundle owns every slice and policy pointer. Set-like collections are
// sorted; nil and empty collections have one encoding. Derived digests are never
// accepted from callers. A graph digest hashes its definition with its own digest
// zeroed; the task graph includes the derived execution graph digests.
func canonicalBundle(b GoalBundle) GoalBundle {
	b.Tasks = append([]Task{}, b.Tasks...)
	b.Edges = sortValues(b.Edges)
	for i := range b.Tasks {
		g := &b.Tasks[i].Graph
		g.Development = canonicalDevelopment(g.Development)
		g.Nodes = append([]Node{}, g.Nodes...)
		for j := range g.Nodes {
			n := &g.Nodes[j]
			n.Investigation = cloneInvestigation(n.Investigation)
			if n.InvestigationContinuation != nil {
				m := *n.InvestigationContinuation
				n.InvestigationContinuation = &m
			}
			if n.PrerequisiteAnalysis != nil {
				m := *n.PrerequisiteAnalysis
				m.Source.Checkpoint = slices.Clone(m.Source.Checkpoint)
				n.PrerequisiteAnalysis = &m
			}
			if n.PrerequisiteWork != nil {
				m := *n.PrerequisiteWork
				n.PrerequisiteWork = &m
			}
			if n.PrerequisiteContinuation != nil {
				m := *n.PrerequisiteContinuation
				n.PrerequisiteContinuation = &m
			}
			if n.ReviewTriage != nil {
				m := *n.ReviewTriage
				n.ReviewTriage = &m
			}
			if n.Policy != nil {
				p := *n.Policy
				n.Policy = &p
			}
			if n.ConflictAnalysis != nil {
				m := *n.ConflictAnalysis
				m.Source.Evidence.MergeBases = append([]string{}, m.Source.Evidence.MergeBases...)
				n.ConflictAnalysis = &m
			}
			if n.ConflictRepair != nil {
				m := *n.ConflictRepair
				m.Source.Evidence.MergeBases = append([]string{}, m.Source.Evidence.MergeBases...)
				if m.Command.Assignment != nil {
					a := *m.Command.Assignment
					m.Command.Assignment = &a
				}
				n.ConflictRepair = &m
			}
			n.Outcomes = sortValues(n.Outcomes)
			n.Inputs = sortValues(n.Inputs)
			n.Outputs = sortValues(n.Outputs)
		}
		g.Nodes = sortValues(g.Nodes)
		g.Edges = sortValues(g.Edges)
		g.CompletionNodes = sortValues(g.CompletionNodes)
		g.Revision.ContentDigest = [32]byte{}
		g.Revision.ContentDigest = sha256.Sum256(canonicalJSON(*g))
	}
	b.Tasks = sortValues(b.Tasks)
	b.Graph.ContentDigest = [32]byte{}
	b.Graph.ContentDigest = sha256.Sum256(canonicalJSON(b))
	return b
}
