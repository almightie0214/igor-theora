package flow

import "fmt"

func integrationIncoming(g ExecutionGraph) map[NodeID][]NodeID {
	incoming := make(map[NodeID][]NodeID)
	for _, e := range g.Edges {
		switch e.Kind {
		case OnOutcome:
			incoming[e.To] = append(incoming[e.To], e.From)
		case Consumes:
			if e.Input == "preparation" {
				incoming[e.To] = append(incoming[e.To], e.From)
			}
		}
	}
	return incoming
}

// Target-enabled stages need a successful same-round Prepare ancestor, not just
// a similarly named node elsewhere. Terminal/order-only edges can be satisfied by
// a skipped Prepare and therefore cannot establish reservation ownership.
func validateIntegrationTopology(g ExecutionGraph) error {
	if !validIntegrationKey(g.Development.IntegrationGitTargetKey) {
		return ErrDevelopmentExpansion
	}
	incoming := integrationIncoming(g)
	for _, n := range g.Development.Nodes {
		if n.Retired {
			continue
		}
		switch n.Stage {
		case DevelopmentGate, DevelopmentReview, DevelopmentPublish:
			prepare, ok := integrationAttemptPrepare(g, incoming, n)
			if !ok || prepare.BranchID != n.BranchID || prepare.Round != n.Round {
				return fmt.Errorf("integration attempt for %s: %w", n.ID, ErrDevelopmentExpansion)
			}
		}
	}
	return nil
}

// integrationAttemptPrepare resolves the one exact Prepare ancestor carried by
// typed control or Artifact edges. Branch/round remain validation metadata;
// they never choose between same-round attempts.
func integrationAttemptPrepare(g ExecutionGraph, incoming map[NodeID][]NodeID, stage DevelopmentNodeBinding) (DevelopmentNodeBinding, bool) {
	if stage.Stage == DevelopmentPrepare && !stage.Retired {
		return stage, true
	}
	pending := append([]NodeID(nil), incoming[stage.ID]...)
	seen := make(map[NodeID]bool)
	var prepare DevelopmentNodeBinding
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		n, managed := developmentBinding(g, id)
		if n.Retired {
			continue
		}
		if managed && n.Stage == DevelopmentPrepare {
			if prepare.ID != "" && prepare.ID != n.ID {
				return DevelopmentNodeBinding{}, false
			}
			prepare = n
			continue
		}
		pending = append(pending, incoming[id]...)
	}
	return prepare, prepare.ID != ""
}

func integrationAttemptStage(g ExecutionGraph, prepare NodeID, stage DevelopmentStage) (DevelopmentNodeBinding, bool) {
	anchor, ok := developmentBinding(g, prepare)
	if !ok || anchor.Retired || anchor.Stage != DevelopmentPrepare {
		return DevelopmentNodeBinding{}, false
	}
	if stage == DevelopmentPrepare {
		return anchor, true
	}
	incoming := integrationIncoming(g)
	var out DevelopmentNodeBinding
	for _, candidate := range g.Development.Nodes {
		if candidate.Retired || candidate.Stage != stage || candidate.BranchID != anchor.BranchID || candidate.Round != anchor.Round {
			continue
		}
		owner, found := integrationAttemptPrepare(g, incoming, candidate)
		if !found || owner.ID != prepare {
			continue
		}
		if out.ID != "" {
			return DevelopmentNodeBinding{}, false
		}
		out = candidate
	}
	return out, out.ID != ""
}
