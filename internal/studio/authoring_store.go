package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
)

//go:embed authoring_schema.sql
var authoringSchema string

// AuthoringEdit carries user edits, never a model call receipt or execution
// identity. Source and input are captured once on creation by trusted admission.
type AuthoringEdit struct {
	Project          string
	Case             string
	Principal        string
	Command          string
	ExpectedRevision uint64
	Source           AuthoringSource
	Input            string
	Draft            AuthoringDraft
	ReviewedTaskKeys []string
	CallID           string
}

func (s *Store) SaveAuthoringDraft(ctx context.Context, edit AuthoringEdit) (out AuthoringRevision, err error) {
	if !validKey(edit.Project) || !validKey(edit.Case) || !validKey(edit.Principal) || !validKey(edit.Command) {
		return out, ErrConflict
	}
	if err := validateAuthoringDraft(edit.Draft); err != nil {
		return out, err
	}
	raw, err := json.Marshal(edit)
	if err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var request, snapshot []byte
		err := tx.QueryRowContext(ctx, `SELECT request,snapshot FROM studio_authoring_revisions WHERE project=? AND principal=? AND command=?`, edit.Project, edit.Principal, edit.Command).Scan(&request, &snapshot)
		if err == nil {
			if !bytes.Equal(raw, request) {
				return ErrConflict
			}
			return json.Unmarshal(snapshot, &out)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := validateAuthoringEdit(ctx, tx, edit); err != nil {
			return err
		}
		if err := validateAuthoringCallLink(ctx, tx, edit); err != nil {
			return err
		}
		out = AuthoringRevision{Project: edit.Project, Case: edit.Case, Revision: edit.ExpectedRevision + 1,
			Principal: edit.Principal, Source: edit.Source, Input: edit.Input, Draft: edit.Draft, CallID: edit.CallID}
		out.Digest, _, err = authoringRevisionDigest(out)
		if err != nil {
			return err
		}
		snapshot, err = json.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_authoring_revisions VALUES(?,?,?,?,?,?,?,?)`, out.Project, out.Case, out.Revision, out.Principal, edit.Command, raw, snapshot, out.Digest[:])
		if err != nil {
			return err
		}
		return reserveAuthoringTaskKeys(ctx, tx, out)
	})
	if err != nil {
		return AuthoringRevision{}, err
	}
	// Detach slices from the caller before returning the stored snapshot.
	return s.QueryAuthoringDraft(ctx, out.Project, out.Case, out.Principal, out.Revision)
}

func validateAuthoringEdit(ctx context.Context, tx *sql.Tx, edit AuthoringEdit) error {
	previous, err := queryAuthoringDraft(ctx, tx, edit.Project, edit.Case, 0)
	if errors.Is(err, sql.ErrNoRows) {
		if edit.ExpectedRevision != 0 || edit.Draft.GoalRevision != 1 {
			return ErrConflict
		}
		if err := validateAuthoringSource(edit.Source, edit.Input); err != nil {
			return err
		}
		return validateAuthoringRoomSource(ctx, tx, edit)
	}
	if err != nil {
		return err
	}
	if previous.Principal != edit.Principal || previous.Revision != edit.ExpectedRevision || previous.Input != edit.Input || previous.Source != edit.Source {
		return ErrConflict
	}
	goalRevision := previous.Draft.GoalRevision
	if previous.Draft.Goal != edit.Draft.Goal {
		goalRevision++
	}
	if edit.Draft.GoalRevision != goalRevision {
		return ErrConflict
	}
	return validateAuthoringTaskRevisions(previous.Draft, edit)
}

func validateAuthoringTaskRevisions(previous AuthoringDraft, edit AuthoringEdit) error {
	old := map[string]AuthoringTask{}
	for _, task := range previous.Tasks {
		old[task.Key] = task
	}
	for _, task := range edit.Draft.Tasks {
		prior, exists := old[task.Key]
		reviewed := slices.Contains(edit.ReviewedTaskKeys, task.Key)
		changed := !exists || prior.Title != task.Title || prior.Content != task.Content || !slices.Equal(prior.Predecessors, task.Predecessors)
		if changed || reviewed {
			if task.SourceGoalRevision != edit.Draft.GoalRevision {
				return ErrConflict
			}
		} else if task.SourceGoalRevision != prior.SourceGoalRevision {
			return ErrConflict
		}
	}
	return nil
}

// A deleted key stays reserved. Reusing it would retarget surviving references
// without an explicit edit of those references.
func reserveAuthoringTaskKeys(ctx context.Context, tx *sql.Tx, revision AuthoringRevision) error {
	prior := map[string]bool{}
	if revision.Revision > 1 {
		previous, err := queryAuthoringDraft(ctx, tx, revision.Project, revision.Case, revision.Revision-1)
		if err != nil {
			return err
		}
		for _, task := range previous.Draft.Tasks {
			prior[task.Key] = true
		}
	}
	for _, task := range revision.Draft.Tasks {
		if prior[task.Key] {
			continue
		}
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_authoring_task_keys WHERE project=? AND case_id=? AND task_key=?`, revision.Project, revision.Case, task.Key).Scan(&exists)
		if err != nil {
			return err
		}
		if exists != 0 {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO studio_authoring_task_keys VALUES(?,?,?,?)`, revision.Project, revision.Case, task.Key, revision.Revision); err != nil {
			return err
		}
	}
	return nil
}

// The first slice accepts shared original messages only. A private message
// needs an explicit viewer binding before it can become authoring input.
func validateAuthoringRoomSource(ctx context.Context, tx *sql.Tx, edit AuthoringEdit) error {
	if edit.Source.Kind != "room_message" {
		return nil
	}
	var body string
	err := tx.QueryRowContext(ctx, `SELECT j.body FROM studio_journal j JOIN studio_lanes l ON l.id=j.lane JOIN studio_rooms r ON r.id=l.room WHERE r.project=? AND r.id=? AND j.sequence=? AND j.visibility='shared'`, edit.Project, edit.Source.Room, edit.Source.Message).Scan(&body)
	if err != nil {
		return err
	}
	if body != edit.Input {
		return ErrConflict
	}
	return nil
}

func validateAuthoringSource(source AuthoringSource, input string) error {
	if !authoringText(input, 20000, true) || !validKey(source.ID) || !validKey(source.Revision) || source.Digest != sha256.Sum256([]byte(input)) {
		return ErrConflict
	}
	switch source.Kind {
	case "issue_draft":
		if source.Room != "" || source.Message != "" {
			return ErrConflict
		}
	case "room_message":
		if !validKey(string(source.Room)) || !validKey(source.Message) {
			return ErrConflict
		}
	default:
		return ErrConflict
	}
	return nil
}

func queryAuthoringDraft(ctx context.Context, tx *sql.Tx, project, id string, revision uint64) (out AuthoringRevision, err error) {
	var snapshot []byte
	err = tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_authoring_revisions WHERE project=? AND case_id=? AND (?=0 OR revision=?) ORDER BY revision DESC LIMIT 1`, project, id, revision, revision).Scan(&snapshot)
	if err == nil {
		err = json.Unmarshal(snapshot, &out)
	}
	return out, err
}

func (s *Store) QueryAuthoringDraft(ctx context.Context, project, id, principal string, revision uint64) (out AuthoringRevision, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = queryAuthoringDraft(ctx, tx, project, id, revision)
		if err == nil && out.Principal != principal {
			return ErrConflict
		}
		return err
	})
	if err != nil {
		return AuthoringRevision{}, err
	}
	return out, nil
}
