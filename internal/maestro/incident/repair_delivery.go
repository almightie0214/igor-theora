package incident

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// RepairFlow is the existing Flow command boundary, extended only with bounded
// repair application. Maestro does not dispatch Nodes or mutate Flow storage.
type RepairFlow interface {
	ConflictFlow
	ApplyConflictRepair(context.Context, flow.ConflictRepairCommand) (flow.ConflictRepairReceipt, error)
}

var _ RepairFlow = flow.Root{}

type RepairDelivery struct {
	Command flow.ConflictRepairCommand
	Receipt *flow.ConflictRepairReceipt
}

// DeliverRepair seals a decision before any peer effect. Once sealed, retries
// use exactly that command, even after the current head, policy or graph changes.
// Fresh assessment belongs to a fresh decision, never to uncertain delivery.
func (s *ConflictIncidents) DeliverRepair(ctx context.Context, peer RepairFlow, project flow.ProjectKey, source string, assessment RepairAssessment) (flow.ConflictRepairReceipt, error) {
	delivery, err := s.QueryRepair(ctx, project, source)
	if errors.Is(err, flow.ErrNotFound) {
		command, decideErr := s.DecideRepair(ctx, peer, project, source, assessment)
		if decideErr != nil {
			// Another delivery may have committed while this caller observed the
			// old graph. Recover its sealed request instead of issuing a new one.
			delivery, err = s.QueryRepair(ctx, project, source)
			if err != nil {
				return flow.ConflictRepairReceipt{}, decideErr
			}
		} else {
			delivery, err = s.sealRepair(ctx, project, source, command)
		}
	}
	if err != nil {
		return flow.ConflictRepairReceipt{}, err
	}
	if delivery.Receipt != nil {
		return *delivery.Receipt, nil
	}
	receipt, err := peer.ApplyConflictRepair(ctx, delivery.Command)
	if err != nil {
		return flow.ConflictRepairReceipt{}, err
	}
	if err = validateRepairReceipt(delivery.Command, receipt); err != nil {
		return flow.ConflictRepairReceipt{}, err
	}
	return receipt, s.sealRepairReceipt(ctx, project, source, delivery.Command, receipt)
}

func (s *ConflictIncidents) QueryRepair(ctx context.Context, project flow.ProjectKey, source string) (RepairDelivery, error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	return readRepairDelivery(ctx, s.db, project, source)
}

func readRepairDelivery(ctx context.Context, db incidentReader, project flow.ProjectKey, source string) (out RepairDelivery, err error) {
	var command, receipt []byte
	err = db.QueryRowContext(ctx, "SELECT command,receipt FROM maestro_conflict_repairs WHERE project=? AND source=?", project, source).Scan(&command, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, flow.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	return decodeRepairDelivery(project, source, command, receipt)
}

func decodeRepairDelivery(project flow.ProjectKey, source string, command, receipt []byte) (out RepairDelivery, err error) {
	if err = json.Unmarshal(command, &out.Command); err != nil {
		return out, err
	}
	if out.Command.Project != project || out.Command.Notification != source || !validSealedRepair(out.Command) {
		return RepairDelivery{}, ErrConflictIncident
	}
	if receipt != nil {
		out.Receipt = &flow.ConflictRepairReceipt{}
		if err = json.Unmarshal(receipt, out.Receipt); err != nil {
			return RepairDelivery{}, err
		}
		err = validateRepairReceipt(out.Command, *out.Receipt)
	}
	return out, err
}

func (s *ConflictIncidents) sealRepair(ctx context.Context, project flow.ProjectKey, source string, command flow.ConflictRepairCommand) (out RepairDelivery, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		item, err := readIncident(ctx, tx, project, source)
		if err != nil {
			return err
		}
		if item.Analysis == nil || command.Incident != item.Identity || command.Notification != source || command.Project != project {
			return ErrConflictIncident
		}
		raw, err := json.Marshal(command)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO maestro_conflict_repairs(project,source,command) VALUES(?,?,?) ON CONFLICT(project,source) DO NOTHING", project, source, raw); err != nil {
			return err
		}
		out, err = readRepairDelivery(ctx, tx, project, source)
		return err
	})
	return out, err
}

func (s *ConflictIncidents) sealRepairReceipt(ctx context.Context, project flow.ProjectKey, source string, command flow.ConflictRepairCommand, receipt flow.ConflictRepairReceipt) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		stored, err := readRepairDelivery(ctx, tx, project, source)
		if err != nil {
			return err
		}
		want, _ := json.Marshal(command)
		actual, _ := json.Marshal(stored.Command)
		if !bytes.Equal(want, actual) {
			return ErrConflictIncident
		}
		raw, err := json.Marshal(receipt)
		if err != nil {
			return err
		}
		if stored.Receipt != nil {
			previous, _ := json.Marshal(stored.Receipt)
			if !bytes.Equal(raw, previous) {
				return ErrConflictIncident
			}
			return nil
		}
		_, err = tx.ExecContext(ctx, "UPDATE maestro_conflict_repairs SET receipt=? WHERE project=? AND source=?", raw, project, source)
		return err
	})
}

func validateRepairReceipt(c flow.ConflictRepairCommand, r flow.ConflictRepairReceipt) error {
	if r.Notification != c.Notification || r.Action != c.Action || r.Revision.ID != c.ExpectedRevision.ID || r.Revision.SchemaVersion != c.ExpectedRevision.SchemaVersion {
		return ErrConflictIncident
	}
	if c.Action == flow.ConflictPark || c.Action == flow.ConflictUserDecision {
		if r.Revision != c.ExpectedRevision || len(r.Nodes) != 0 {
			return ErrConflictIncident
		}
	} else if r.Revision.Revision <= c.ExpectedRevision.Revision || r.Revision.Revision-c.ExpectedRevision.Revision != 1 || !validReceiptNodes(r.Nodes) {
		return ErrConflictIncident
	}
	return nil
}

func validSealedRepair(c flow.ConflictRepairCommand) bool {
	id, digest := c.CommandID, c.Digest
	c.CommandID, c.Digest = "", [32]byte{}
	raw, err := json.Marshal(c)
	return err == nil && sha256.Sum256(raw) == digest && id == c.Incident+"/repair/"+hex.EncodeToString(digest[:])
}

func validReceiptNodes(nodes []flow.NodeID) bool {
	seen := make(map[flow.NodeID]bool)
	for _, node := range nodes {
		if node == "" || seen[node] {
			return false
		}
		seen[node] = true
	}
	return len(nodes) != 0
}
