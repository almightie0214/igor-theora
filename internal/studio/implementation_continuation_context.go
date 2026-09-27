package studio

import (
	"context"
	"slices"
	"strings"
)

// Route correction carries public model and Tool history into the new Run.
// Fixed admission and private continuation are rebuilt under the new route.
func (s *Store) workContinuationHistory(ctx context.Context, current RunManifest) ([]InvocationContent, []NativeCallMapping, error) {
	head, eligible, err := s.workContinuationContext(ctx, current)
	if err != nil || !eligible {
		return nil, nil, err
	}
	return portableWorkHistory(head.Invocation.Content), slices.Clone(head.Mappings), nil
}

func (s *Store) workContinuationContext(ctx context.Context, current RunManifest) (ContextView, bool, error) {
	previousID := current.Admission.Budget.PreviousRun
	if previousID == "" {
		return ContextView{}, false, nil
	}
	previous, err := s.RunManifest(ctx, current.Admission.Lane.Room.Project, previousID)
	if err != nil {
		return ContextView{}, false, err
	}
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return ContextView{}, false, err
	}
	if result.Outcome != "account_unavailable" {
		return ContextView{}, false, nil
	}
	head, err := s.ContextHead(ctx, previous.Admission.Lane, previous.ID)
	if err != nil {
		return ContextView{}, false, err
	}
	if head.Invocation == nil {
		if head.Rejected != nil && head.Rejected.Selection {
			return s.workContinuationContext(ctx, previous)
		}
		return ContextView{}, false, ErrConflict
	}
	return head, true, nil
}

func portableWorkHistory(content []InvocationContent) []InvocationContent {
	out := make([]InvocationContent, 0, len(content))
	for _, item := range content {
		if item.Kind == InvocationContentRetrieval || strings.HasPrefix(item.ID, "protected-context-") || item.ID == OwnerBriefingContentID {
			continue
		}
		out = append(out, item)
	}
	return out
}

func (s *Store) proveWorkContinuationHistory(ctx context.Context, c CodexDispatchCommand, history *privateHistoryProof) error {
	current, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return err
	}
	head, eligible, err := s.workContinuationContext(ctx, current)
	if err != nil || !eligible {
		return err
	}
	for _, item := range portableWorkHistory(head.Invocation.Content) {
		if err := requirePrivateHistoryItem(c.Request.Content, item, head.Run, &history.cursor); err != nil {
			return err
		}
	}
	for _, mapping := range head.Mappings {
		if _, duplicate := history.mappings[mapping.StudioCall]; duplicate {
			return ErrConflict
		}
		history.mappings[mapping.StudioCall] = mapping
	}
	return nil
}
