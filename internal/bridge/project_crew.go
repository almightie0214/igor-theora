package bridge

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func ensureProjectCrew(ctx context.Context, owner crew.Root, project crew.ProjectKey, contractRepository string) error {
	if _, err := owner.QueryCurrent(ctx, project); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !filepath.IsAbs(contractRepository) {
		return invalidConfiguration(errors.New("project Crew initialization requires an absolute Role contract repository"))
	}
	registry := crew.DefaultRegistry()
	ids := make([]crew.RoleID, 0, len(registry.Roles))
	for _, role := range registry.Roles {
		ids = append(ids, role.ID)
	}
	contracts, err := crew.LoadRoleContracts(contractRepository, ids)
	if err != nil {
		return invalidConfiguration(err)
	}
	_, err = owner.Publish(ctx, crew.PublishCommand{Project: project, Command: "initialize-project-crew", Registry: registry, Contracts: contracts})
	return err
}
