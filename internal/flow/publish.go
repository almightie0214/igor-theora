package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

var (
	ErrIdempotencyConflict = errors.New("idempotency_conflict")
	ErrRevisionConflict    = errors.New("revision_conflict")
	ErrRevisionLocked      = errors.New("revision_locked")
	ErrIdentityConflict    = errors.New("identity_conflict")
	ErrNotFound            = errors.New("not_found")
)

// PublishCommand is a complete static bundle, not a patch. Expected revision zero
// means first publish; replacement requires the current revision and its successor.
type PublishCommand struct {
	Project                 ProjectKey
	CommandID               string
	ExpectedCurrentRevision uint64
	Bundle                  GoalBundle
}

type PublishReceipt struct {
	GoalID GoalID
	Graph  GraphRevision
}

// Open initializes Flow persistence without taking DB close ownership. Runtime
// recovery/admission is a separate boundary; this does not dispatch executions.
func Open(ctx context.Context, db *sql.DB) (Root, error) {
	s, err := newStore(ctx, db)
	return Root{store: s}, err
}

func (r Root) Publish(ctx context.Context, c PublishCommand) (PublishReceipt, error) {
	var receipt PublishReceipt
	if r.store == nil {
		return receipt, errors.New("Flow persistence not initialized")
	}
	if err := validatePublishUTF8(c); err != nil {
		return receipt, err
	}
	if blank(c.CommandID) {
		return receipt, invalid(InvalidDefinition, "command_id", "required")
	}
	if blank(c.Project) || c.Project != c.Bundle.Project {
		return receipt, invalid(InvalidScope, "project", "project namespace mismatch or empty")
	}
	c.Bundle = canonicalBundle(c.Bundle)
	digest := publishCommandDigest(c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadPublishReceipt(ctx, tx, c.Project, c.CommandID, digest, &receipt)
		if err != nil || found {
			return err
		}
		if err := ValidateBundle(c.Project, c.Bundle); err != nil {
			return err
		}
		if err := validateDevelopmentInitial(c.Bundle); err != nil {
			return err
		}
		if err := checkPublish(ctx, tx, c); err != nil {
			return err
		}
		if err := persistBundle(ctx, tx, c.Bundle); err != nil {
			return err
		}
		receipt = PublishReceipt{c.Bundle.ID, c.Bundle.Graph}
		data := canonicalJSON(receipt)
		if _, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,entity_id,command_id,evidence) VALUES(?,?,?,?)", c.Project, c.Bundle.ID, c.CommandID, data); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO flow_receipts VALUES(?,?,?,?)", c.Project, c.CommandID, digest[:], data)
		return err
	})
	if err != nil {
		return PublishReceipt{}, err
	}
	return receipt, nil
}

func publishCommandDigest(c PublishCommand) [32]byte {
	return sha256.Sum256(canonicalJSON(struct {
		Kind    string
		Payload PublishCommand
	}{"publish", c}))
}

// QueryPublishReceipt resolves a lost publish response without mutation
// authority. The caller must still authenticate read access to this Project.
func (r Root) QueryPublishReceipt(ctx context.Context, c PublishCommand) (receipt PublishReceipt, found bool, err error) {
	if r.store == nil {
		return receipt, false, errors.New("Flow persistence not initialized")
	}
	if err := validatePublishUTF8(c); err != nil {
		return receipt, false, err
	}
	if blank(c.Project) || c.Project != c.Bundle.Project || blank(c.CommandID) {
		return receipt, false, ErrIdentityConflict
	}
	c.Bundle = canonicalBundle(c.Bundle)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var err error
		found, err = loadPublishReceipt(ctx, tx, c.Project, c.CommandID, publishCommandDigest(c), &receipt)
		return err
	})
	return receipt, found, err
}

func loadPublishReceipt(ctx context.Context, tx *sql.Tx, project ProjectKey, command string, digest [32]byte, receipt *PublishReceipt) (bool, error) {
	var stored, data []byte
	err := tx.QueryRowContext(ctx, "SELECT payload_digest,result_identity FROM flow_receipts WHERE project=? AND command_id=?", project, command).Scan(&stored, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !equalDigest(stored, digest) {
		return false, ErrIdempotencyConflict
	}
	return true, json.Unmarshal(data, receipt)
}

func equalDigest(data []byte, digest [32]byte) bool {
	return len(data) == len(digest) && [32]byte(data) == digest
}

// QueryBundle returns an owned immutable definition snapshot. Revision zero means
// current; historical lookup stays bound to the explicitly scoped Goal.
func (r Root) QueryBundle(ctx context.Context, project ProjectKey, goal GoalID, revision uint64) (GoalBundle, error) {
	var b GoalBundle
	if blank(project) || blank(goal) {
		return b, invalid(InvalidScope, "query", "project and goal required")
	}
	if r.store == nil {
		return b, errors.New("Flow persistence not initialized")
	}
	if revision == 0 {
		var out GoalBundle
		err := r.store.write(ctx, func(tx *sql.Tx) error {
			s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: goal})
			out = s.Bundle
			return err
		})
		return out, err
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return b, err
	}
	defer conn.Close()
	var data []byte
	err = conn.QueryRowContext(ctx, `SELECT g.definition FROM flow_goals AS o JOIN flow_graphs AS g
 ON g.project=o.project AND g.id=o.graph_id AND g.goal_id=o.id AND g.kind='task'
 WHERE o.project=? AND o.id=? AND g.revision=CASE WHEN ?=0 THEN o.graph_revision ELSE ? END`, project, goal, revision, revision).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	if err != nil {
		return b, err
	}
	err = json.Unmarshal(data, &b)
	return b, err
}
