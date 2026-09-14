package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var ErrIntegrationIntentExists = errors.New("integration_intent_exists")

// IntegrationCandidateEvidence is normalized by trusted composition after
// authenticating the retained Studio candidate and implementation receipts.
// Flow does not resolve external object paths or infer Git ancestry.
// IntegrationGitTargetKey is the pinned repository/ref key (including local/remote
// scope); IntegrationBranchRef is the full publication ref.
// PrepareRun binds the receipt provenance; ImplementationCommit is immutable C.
type IntegrationCandidateEvidence struct {
	Binding                                                                         ReviewBinding
	IntegrationGitTargetKey, IntegrationBranchRef, ImplementationCommit, PrepareRun string
}

type AdmitIntegrationCommand struct {
	CommandID string
	Request   ExecutionRequest
	Candidate IntegrationCandidateEvidence
}

// IntegrationIntent is durable evidence, never reusable mutation authority.
// Unknown is conservative from creation: a lost response/commit may have been
// followed by a Git effect. Only reconciliation may consume a replay/query.
type IntegrationIntent struct {
	Identity    string
	Reservation string
	Request     ExecutionRequest
	Candidate   IntegrationCandidateEvidence
	State       string
}

type IntegrationAdmission struct {
	Intent          IntegrationIntent
	MutationAllowed bool
}

// AdmitIntegration commits intent, audit and receipt before returning a one-shot
// mutation admission. No external I/O runs under the transaction. Replays return
// the original intent WITHOUT fresh mutation authority, including after restart.
func (r Root) AdmitIntegration(ctx context.Context, c AdmitIntegrationCommand) (IntegrationAdmission, error) {
	var out IntegrationAdmission
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Request.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("integration_intent", c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Request.Project, c.CommandID, digest, &out.Intent)
		if err != nil || found {
			return err
		}
		// A different command must not create another intent for the same reservation
		// or Run, even when its original claim has expired or the runtime restarted.
		if err := rejectDuplicateIntegrationIntent(ctx, tx, c.Request); err != nil {
			return err
		}
		if err := r.store.validateIntegrationAdmission(ctx, tx, c); err != nil {
			return err
		}
		out.Intent = IntegrationIntent{Identity: hex.EncodeToString(digest[:]), Reservation: c.Request.Integration.Identity, Request: c.Request, Candidate: c.Candidate, State: "unknown"}
		if err := persistIntegrationIntent(ctx, tx, c.CommandID, digest, out.Intent); err != nil {
			return err
		}
		out.MutationAllowed = true
		return nil
	})
	if err != nil {
		return IntegrationAdmission{}, err
	}
	return out, nil
}

func rejectDuplicateIntegrationIntent(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	reservation := ""
	if q.Integration != nil {
		reservation = q.Integration.Identity
	}
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_integration_intents WHERE reservation=? OR (project=? AND run_id=?))`, reservation, q.Project, q.RunID).Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return ErrIntegrationIntentExists
	}
	return nil
}

func persistIntegrationIntent(ctx context.Context, tx *sql.Tx, command string, digest [32]byte, intent IntegrationIntent) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_integration_intents(identity,reservation,project,run_id,state,evidence) VALUES(?,?,?,?,?,?)`, intent.Identity, intent.Reservation, intent.Request.Project, intent.Request.RunID, intent.State, canonicalJSON(intent))
	if err != nil {
		return err
	}
	return persistCommand(ctx, tx, intent.Request.Project, command, intent.Identity, intent.Request.RunID, digest, intent)
}

// QueryIntegrationIntent exposes reconciliation evidence only. It neither
// requires the old Run to be active nor transfers its authority to a new Run.
func (r Root) QueryIntegrationIntent(ctx context.Context, project ProjectKey, identity string) (IntegrationIntent, error) {
	var out IntegrationIntent
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(project, identity); err != nil {
		return out, err
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	var raw []byte
	var state string
	if err := conn.QueryRowContext(ctx, "SELECT i.evidence,COALESCE(s.outcome,i.state) FROM flow_integration_intents i LEFT JOIN flow_integration_settlements s ON s.intent=i.identity WHERE i.project=? AND i.identity=?", project, identity).Scan(&raw, &state); err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	out.State = state
	return out, err
}
