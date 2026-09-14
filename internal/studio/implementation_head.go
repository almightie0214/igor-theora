package studio

import "context"

// PrepareImplementationHead imports the current operator-pinned target history
// without moving source refs. Caller holds the approved source object-store lease.
// Prepare will observe H again; this initial base is not publication authority.
func PrepareImplementationHead(ctx context.Context, repository string, target IntegrationGitTarget) (string, error) {
	before, err := validateIntegrationSource(ctx, repository, target)
	if err != nil {
		return "", err
	}
	head, err := ObserveIntegrationHead(ctx, target)
	if err != nil {
		return "", err
	}
	if err = transportIntegrationObjects(ctx, target.GitRepository, repository, head); err != nil {
		return "", err
	}
	after, err := validateIntegrationSource(ctx, repository, target)
	if err != nil {
		return "", err
	}
	if before != after {
		return "", ErrConflict
	}
	current, err := ObserveIntegrationHead(ctx, target)
	if err != nil {
		return "", err
	}
	if current != head {
		return "", ErrConflict
	}
	return head, nil
}
