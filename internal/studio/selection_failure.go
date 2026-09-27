package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Classified at the actual selection boundary. These diagnostics do not change
// candidate eligibility, reservation policy, or proof of no model dispatch.
type accountSelectionFailure struct {
	Reasons  []string
	Blockers []AccountSelectionBlocker
	cause    error
}

type AccountSelectionBlocker struct {
	AccountName string
	AccountRef  string
	Reason      string
}

func (e *accountSelectionFailure) Error() string { return e.cause.Error() }
func (e *accountSelectionFailure) Unwrap() error { return e.cause }

func selectionFailure(cause error, reasons ...string) error {
	return &accountSelectionFailure{Reasons: reasons, cause: cause}
}

func accountSelectionError(account AccountSnapshot, err error) error {
	if !errors.Is(err, ErrAccountUnavailable) {
		return err
	}
	reasons := selectionFailureReasons(err)
	blockers := make([]AccountSelectionBlocker, 0, len(reasons))
	for _, reason := range reasons {
		blockers = append(blockers, AccountSelectionBlocker{AccountName: boundedStudioText(account.Spec.Name, 32), AccountRef: publicAccountRef(account.ID), Reason: reason})
	}
	return &accountSelectionFailure{Reasons: reasons, Blockers: blockers, cause: err}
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

func selectionFailureBlockers(err error) []AccountSelectionBlocker {
	var failure *accountSelectionFailure
	if errors.As(err, &failure) {
		return append([]AccountSelectionBlocker(nil), failure.Blockers...)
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
	return accountSelectionError(a, selectionFailure(ErrAccountUnavailable, reasons...))
}

func uniqueSelectionReasons(reasons []string) []string {
	slices.Sort(reasons)
	return slices.Compact(reasons)
}

func uniqueSelectionBlockers(blockers []AccountSelectionBlocker) []AccountSelectionBlocker {
	slices.SortFunc(blockers, func(a, b AccountSelectionBlocker) int {
		if a.AccountRef != b.AccountRef {
			return strings.Compare(a.AccountRef, b.AccountRef)
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	return slices.CompactFunc(blockers, func(a, b AccountSelectionBlocker) bool {
		return a.AccountRef == b.AccountRef && a.Reason == b.Reason
	})
}

func publicAccountRef(id AccountID) string {
	value := string(id)
	if len(value) <= 64 && !strings.ContainsAny(value, `"\`) {
		return value
	}
	digest := sha256.Sum256([]byte(value))
	return fmt.Sprintf("account-%x", digest[:8])
}

// A later turn can fail selection before HTTP while earlier effects still need
// reconciliation. Append diagnostics without sealing the loop or clearing holds.
func (s *Store) recordSelectionFailure(ctx context.Context, c SelectionCommand, cause error) error {
	if err := s.persistSelectionFailure(ctx, c, cause); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func (s *Store) persistSelectionFailure(ctx context.Context, c SelectionCommand, cause error) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	blockers := selectionFailureBlockers(cause)
	if len(blockers) == 0 {
		for _, reason := range selectionFailureReasons(cause) {
			blockers = append(blockers, AccountSelectionBlocker{Reason: reason})
		}
	}
	for _, blocker := range blockers {
		observation := RunSelectionObservation{Invocation: c.Invocation, AccountName: blocker.AccountName, AccountRef: blocker.AccountRef, Reason: blocker.Reason}
		raw, _ := json.Marshal(observation)
		digest := sha256.Sum256(raw)
		_, err := s.appendEvidence(persist, EvidenceCommand{Lane: c.Lane, Run: c.Run, Command: fmt.Sprintf("selection-failure/%x", digest[:12]), Kind: EvidenceSelectionFailure, Invocation: c.Invocation, Reference: string(raw), Digest: digest})
		if err != nil {
			return err
		}
	}
	return nil
}
