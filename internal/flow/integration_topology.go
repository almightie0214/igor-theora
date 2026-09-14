package flow

// Target-enabled stages need a successful same-round Prepare ancestor, not just
// a similarly named node elsewhere. Terminal/order-only edges can be satisfied by
// a skipped Prepare and therefore cannot establish reservation ownership.
func validateIntegrationTopology(g ExecutionGraph) error {
	if g.Development.IntegrationGitTargetKey == "" {
		return nil
	}
	if !validIntegrationKey(g.Development.IntegrationGitTargetKey) {
		return ErrDevelopmentExpansion
	}
	incoming := make(map[NodeID][]NodeID)
	for _, e := range g.Edges {
		switch e.Kind {
		case RequiresSuccess, OnOutcome, Consumes:
			incoming[e.To] = append(incoming[e.To], e.From)
		}
	}
	for _, n := range g.Development.Nodes {
		if n.Retired {
			continue
		}
		switch n.Stage {
		case DevelopmentGate, DevelopmentReview, DevelopmentPublish:
			if !hasIntegrationPrepareAncestor(g, incoming, n) {
				return ErrDevelopmentExpansion
			}
		}
	}
	return nil
}

func hasIntegrationPrepareAncestor(g ExecutionGraph, incoming map[NodeID][]NodeID, stage DevelopmentNodeBinding) bool {
	pending := append([]NodeID(nil), incoming[stage.ID]...)
	seen := make(map[NodeID]bool)
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		n, _ := developmentBinding(g, id)
		if n.Retired {
			continue
		}
		if n.Stage == DevelopmentPrepare && n.BranchID == stage.BranchID && n.Round == stage.Round {
			return true
		}
		pending = append(pending, incoming[id]...)
	}
	return false
}
