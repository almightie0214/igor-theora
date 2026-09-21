package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// Classified at the actual selection boundary. These diagnostics do not change
// candidate eligibility, reservation policy, or proof of no model dispatch.
type accountSelectionFailure struct {
	Reasons []string
	cause   error
}

func (e *accountSelectionFailure) Error() string { return e.cause.Error() }
func (e *accountSelectionFailure) Unwrap() error { return e.cause }

func selectionFailure(cause error, reasons ...string) error {
	return &accountSelectionFailure{Reasons: reasons, cause: cause}
}

func selectionFailureReasons(err error) []string {
	var failure *accountSelectionFailure
	if errors.As(err, &failure) {
		return append([]string(nil), failure.Reasons...)
	}
	var parked *codexContextPark
	if errors.As(err, &parked) && parked.reason != "" {
		return []string{parked.reason}
	}
	return nil
}

func unavailableAccount(a AccountSnapshot) error {
	var reasons []string
	if a.Spec.Auth != AuthReady || a.CredentialRevision == "" || a.PrincipalRef == "" {
		reasons = append(reasons, "account_authentication_required")
	}
	if !a.Spec.Active || a.Spec.Concurrency == 0 || len(reasons) == 0 {
		reasons = append(reasons, "account_configuration_required")
	}
	return selectionFailure(ErrAccountUnavailable, reasons...)
}

func uniqueSelectionReasons(reasons []string) []string {
	slices.Sort(reasons)
	return slices.Compact(reasons)
}

// A later turn can fail selection before HTTP while earlier effects still need
// reconciliation. Append diagnostics without sealing the loop or clearing holds.
func (s *Store) recordSelectionFailure(ctx context.Context, c SelectionCommand, cause error) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	for _, reason := range selectionFailureReasons(cause) {
		raw, _ := json.Marshal([]string{string(c.Run), c.Invocation, reason})
		_, err := s.appendEvidence(persist, EvidenceCommand{Lane: c.Lane, Run: c.Run, Command: "selection-failure/" + c.Invocation + "/" + reason, Kind: EvidenceSelectionFailure, Invocation: c.Invocation, Reference: reason, Digest: sha256.Sum256(raw)})
		if err != nil {
			return errors.Join(cause, err)
		}
	}
	return cause
}
