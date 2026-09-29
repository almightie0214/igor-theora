package studio

import (
	"context"
	"slices"
)

// A new execution attempt resumes the selected Session's exact active history.
// Execution settings and compatible private data follow current admission.
func (s *Store) workContinuationHistory(ctx context.Context, current RunManifest) (CodexRequestInput, []NativeCallMapping, error) {
	head, eligible, err := s.workContinuationContext(ctx, current)
	if err != nil || !eligible {
		return CodexRequestInput{}, nil, err
	}
	return CodexRequestInput{Content: portableWorkHistory(head.Invocation.Content), Retrieval: slices.Clone(head.Invocation.Retrieval)}, slices.Clone(head.Mappings), nil
}

func (s *Store) workContinuationContext(ctx context.Context, current RunManifest) (ContextView, bool, error) {
	if current.Admission.SessionSource == nil {
		return ContextView{}, false, nil
	}
	head, err := s.sessionHistory(ctx, current)
	if err != nil {
		return ContextView{}, false, err
	}
	if head.Run == current.ID {
		return ContextView{}, false, nil
	}
	if head.Invocation == nil {
		return ContextView{}, false, ErrConflict
	}
	return head, true, nil
}

func portableWorkHistory(content []InvocationContent) []InvocationContent {
	return slices.Clone(content)
}
