package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/internal/crew"
)

// Assignment comes from Crew through trusted Bridge admission, never model or
// HTTP-provided role material. Authoring keeps the request and a CallID link;
// selection, intent, response and usage remain in the common call journal.
type AuthoringCallRequest struct {
	Project    string
	Case       string
	Revision   uint64
	Digest     [32]byte
	Principal  string
	Authority  string
	Request    string
	Assignment crew.AuthoringAssignment
}

type AuthoringCallResult struct {
	CallID   string
	State    string
	Proposal *AuthoringDraft  `json:",omitempty"`
	Usage    *InvocationUsage `json:",omitempty"`
	Reason   string           `json:",omitempty"`
}

func validateAuthoringAssignment(request AuthoringCallRequest) error {
	assignment := request.Assignment
	want := assignment.Digest
	assignment.Digest = crew.Digest{}
	raw, err := json.Marshal(assignment)
	if err != nil {
		return err
	}
	if sha256.Sum256(raw) != want || assignment.Purpose != "goal_authoring" || assignment.Output != "authoring_proposal" || assignment.Instructions == "" {
		return ErrConflict
	}
	source, err := json.Marshal(assignment.Source)
	if err != nil {
		return err
	}
	if _, err := CaptureCrewMaterial(source, assignment.SourceDigest); err != nil {
		return err
	}
	if string(assignment.Source.Project) != request.Project || len(assignment.Source.Tools) != 0 {
		return ErrConflict
	}
	return nil
}

func (s *Store) recordAuthoringCall(ctx context.Context, c AuthoringCallRequest) (revision AuthoringRevision, err error) {
	if !validKey(c.Request) || !validKey(c.Authority) || !validKey(c.Principal) {
		return revision, ErrConflict
	}
	if err := validateAuthoringAssignment(c); err != nil {
		return revision, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return revision, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		revision, err = queryAuthoringDraft(ctx, tx, c.Project, c.Case, c.Revision)
		if err != nil {
			return err
		}
		if revision.Digest != c.Digest || revision.Principal != c.Principal {
			return ErrConflict
		}
		var previous []byte
		err = tx.QueryRowContext(ctx, `SELECT request FROM studio_authoring_calls WHERE project=? AND principal=? AND request_id=?`, c.Project, c.Principal, c.Request).Scan(&previous)
		if err == nil {
			if !bytes.Equal(previous, raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_authoring_calls VALUES(?,?,?,?,?,?)`, c.Project, c.Principal, c.Request, c.Case, c.Revision, raw)
		return err
	})
	return revision, err
}

func authoringCallInput(c AuthoringCallRequest, revision AuthoringRevision) (CallOwner, admittedRoute, string, error) {
	input, err := json.Marshal(struct {
		Source AuthoringSource
		Input  string
		Draft  AuthoringDraft
	}{revision.Source, revision.Input, revision.Draft})
	if err != nil {
		return CallOwner{}, admittedRoute{}, "", err
	}
	raw, err := json.Marshal(c.Assignment.Source.Route)
	if err != nil {
		return CallOwner{}, admittedRoute{}, "", err
	}
	var route admittedRoute
	if err := json.Unmarshal(raw, &route); err != nil {
		return CallOwner{}, route, "", err
	}
	owner := CallOwner{Kind: "authoring", Project: c.Project, Authoring: AuthoringCallBinding{Case: c.Case, Revision: c.Revision, InputDigest: sha256.Sum256(input), Principal: c.Principal, Authority: c.Authority, RoleDigest: c.Assignment.Digest}}
	return owner, route, string(input), validateCodexRoute(route)
}

func authoringInvocation(c AuthoringCallRequest, selected SelectionReceipt, input string) (InvocationRequest, error) {
	route := c.Assignment.Source.Route
	if selected.Catalog == nil {
		return InvocationRequest{}, ErrConflict
	}
	request := InvocationRequest{ID: selected.Binding.Invocation, Scope: InvocationScope{Provider: route.Provider, Principal: selected.Catalog.Scope.Principal, Model: route.Model, Protocol: route.Protocol},
		RouteRevision: selected.Catalog.CatalogRevision, CapabilityRevision: route.Protocol, Effort: route.Effort, Tier: route.Tier,
		Required: []Capability{Text}, Instructions: []string{c.Assignment.Source.Contract.Content, c.Assignment.Instructions},
		Content: []InvocationContent{{ID: "authoring-input", Kind: "text", Role: "user", Text: input}}, Tools: []InvocationToolDefinition{}, Private: []InvocationPrivateRef{}, OutputContract: "authoring_proposal"}
	return request, validateInvocationRequest(request)
}

func parseAuthoringCallResult(call string, out DispatchEvidence, goalRevision uint64) AuthoringCallResult {
	result := AuthoringCallResult{CallID: call, State: "response_unknown"}
	if out.Invocation == nil {
		return result
	}
	result.Usage = &out.Invocation.Result.Usage
	if out.Invocation.NoDispatch {
		result.State = "not_dispatched"
		return result
	}
	if out.Invocation.Result.Terminal.Effect != "ended" {
		return result
	}
	var text strings.Builder
	for _, item := range out.Invocation.Result.Content {
		if item.Kind != "text" || item.Role != "assistant" {
			result.State = "invalid_proposal"
			result.Reason = "Authoring may return text only."
			return result
		}
		text.WriteString(item.Text)
	}
	proposal, err := ParseAuthoringProposal([]byte(text.String()), goalRevision)
	if err != nil {
		result.State = "invalid_proposal"
		result.Reason = "The model response does not match the authoring proposal contract."
		return result
	}
	result.State, result.Proposal = "completed", &proposal
	return result
}
