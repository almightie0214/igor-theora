package incident

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

type PrerequisiteFlow interface {
	RedesignPrerequisite(context.Context, flow.RedesignPrerequisiteCommand) (flow.ResumeReceipt, error)
	QueryPrerequisites(context.Context, flow.ProjectKey) ([]flow.PrerequisiteQuery, error)
	RequestPrerequisiteAnalysis(context.Context, flow.PrerequisiteRequest) (flow.PrerequisiteReceipt, error)
	ApplyPrerequisite(context.Context, flow.PrerequisiteCommand) (flow.PrerequisiteReceipt, error)
	ReleasePrerequisite(context.Context, flow.PrerequisiteRequest) (flow.ResumeReceipt, error)
}

var _ PrerequisiteFlow = flow.Root{}

const prerequisiteSchema = `CREATE TABLE IF NOT EXISTS maestro_prerequisite_designs (
 project TEXT NOT NULL,source TEXT NOT NULL,command BLOB NOT NULL,
 PRIMARY KEY(project,source));`

// Conductor design runs through Flow's existing scheduler. Only accepted work
// becomes checkpoint two. Incomplete model drafts never become sealed commands.
func (s *ConflictIncidents) ReconcilePrerequisites(ctx context.Context, peer PrerequisiteFlow, project flow.ProjectKey) error {
	items, err := peer.QueryPrerequisites(ctx, project)
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range items {
		if item.Released {
			continue
		}
		if err = s.reconcilePrerequisite(ctx, peer, item); err != nil {
			failures = append(failures, fmt.Errorf("prerequisite %s: %w", item.Source.Run, err))
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) reconcilePrerequisite(ctx context.Context, peer PrerequisiteFlow, item flow.PrerequisiteQuery) error {
	n := item.Source
	if item.Analysis == nil {
		_, err := peer.RequestPrerequisiteAnalysis(ctx, flow.PrerequisiteRequest{Project: n.Project, Source: n.Run, CommandID: n.Run + "/prerequisite-analysis"})
		if err != nil {
			return err
		}
		return nil // Next ordinary peer observation reads the scheduled design.
	}
	command, err := s.prerequisiteCommand(ctx, n.Project, n.Run)
	if errors.Is(err, flow.ErrNotFound) {
		if item.Proposal == nil {
			return requestPrerequisiteRedesign(ctx, peer, item)
		}
		command, err = decidePrerequisite(item)
		if err != nil {
			return err
		}
		command, err = s.sealPrerequisite(ctx, command)
	}
	if err != nil {
		return err
	}
	applied, err := peer.ApplyPrerequisite(ctx, command)
	if err != nil {
		return err
	}
	if applied.Source != command.Source || applied.Node != flow.NodeID(command.Source+"/prerequisite") || applied.Revision.ID != command.Design.ExpectedRevision.ID || applied.Revision.Revision != command.Design.ExpectedRevision.Revision+1 {
		return flow.ErrPrerequisite
	}
	released, err := peer.ReleasePrerequisite(ctx, flow.PrerequisiteRequest{Project: n.Project, Source: n.Run, CommandID: n.Run + "/prerequisite-release"})
	if err != nil {
		return err
	}
	if !released.Resumed || released.RunID != command.Source {
		return flow.ErrPrerequisite
	}
	return nil
}

func requestPrerequisiteRedesign(ctx context.Context, peer PrerequisiteFlow, item flow.PrerequisiteQuery) error {
	if item.RedesignRun == "" {
		return nil
	}
	n := item.Source
	receipt, err := peer.RedesignPrerequisite(ctx, flow.RedesignPrerequisiteCommand{Project: n.Project, Source: n.Run, ExpectedRun: item.RedesignRun, CommandID: n.Run + "/prerequisite-redesign/" + item.RedesignRun})
	if err != nil {
		return err
	}
	if !receipt.Resumed || receipt.RunID != item.RedesignRun {
		return flow.ErrPrerequisite
	}
	return nil
}

func decidePrerequisite(item flow.PrerequisiteQuery) (out flow.PrerequisiteCommand, err error) {
	var proposal crew.RepairProposal
	if json.Unmarshal(item.Proposal.Payload, &proposal) != nil || crew.ValidatePrerequisiteProposal(proposal) != nil {
		return out, flow.ErrPrerequisite
	}
	raw, err := json.Marshal(proposal.Prerequisite)
	if err != nil {
		return out, err
	}
	var design flow.PrerequisiteDesign
	if err = json.Unmarshal(raw, &design); err != nil {
		return out, err
	}
	n := item.Source
	if design.Source != n.Run || design.Before != n.Node || design.After != n.After || design.ExpectedRevision != item.Analysis.Revision {
		return out, flow.ErrPrerequisite
	}
	return flow.PrerequisiteCommand{Project: n.Project, CommandID: n.Run + "/prerequisite-apply", Source: n.Run, AnalysisRun: item.AcceptedRun, ProposalArtifact: item.Proposal.Binding.ID, ProposalDigest: item.Proposal.Digest, Design: design}, nil
}

func readPrerequisiteCommand(ctx context.Context, db incidentReader, project flow.ProjectKey, source string) (out flow.PrerequisiteCommand, err error) {
	var raw []byte
	err = db.QueryRowContext(ctx, `SELECT command FROM maestro_prerequisite_designs WHERE project=? AND source=?`, project, source).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, flow.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.Project != project || out.Source != source || out.CommandID != source+"/prerequisite-apply" {
		return out, flow.ErrPrerequisite
	}
	return
}

func (s *ConflictIncidents) prerequisiteCommand(ctx context.Context, project flow.ProjectKey, source string) (flow.PrerequisiteCommand, error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	return readPrerequisiteCommand(ctx, s.db, project, source)
}

func (s *ConflictIncidents) sealPrerequisite(ctx context.Context, c flow.PrerequisiteCommand) (out flow.PrerequisiteCommand, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		raw, e := json.Marshal(c)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO maestro_prerequisite_designs(project,source,command) VALUES(?,?,?) ON CONFLICT(project,source) DO NOTHING`, c.Project, c.Source, raw); e != nil {
			return e
		}
		out, e = readPrerequisiteCommand(ctx, tx, c.Project, c.Source)
		return e
	})
	return
}
