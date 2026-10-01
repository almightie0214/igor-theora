// Package budgetplan defines advice and receipts exchanged by budget owners.
// It has no storage, lifecycle, provider or authority implementation.
package budgetplan

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

var ErrInvalid = errors.New("invalid token allocation evidence")
var ErrStale = errors.New("token allocation evidence changed")
var ErrUnknown = errors.New("token usage requires settlement")
var ErrCeiling = errors.New("automatic allocation policy ceiling reached")

type Policy struct {
	Reference  string
	Supervisor string
	// Optional cumulative local allocation ceiling; never a remote hard cap.
	Maximum *uint64
}

func (p Policy) Validate() error {
	if strings.TrimSpace(p.Reference) == "" || strings.TrimSpace(p.Supervisor) == "" {
		return ErrInvalid
	}
	return nil
}

type Allocation struct {
	Submission string
	Event      string
	SourceRun  string
	Position   uint64
	Total      uint64
	Policy     Policy
	Decision   string
	Correction string
	Plan       string
	Recovery   string
}

type Sample struct {
	Invocation    string
	Input, Output uint64
}

// Observation binds actual accounting and current work separately. Evidence
// contains the checkpoint, task contract and subsequent durable work receipts.
type Observation struct {
	Submitted                 bool
	Account, Run, Meter, Work string
	Used                      *uint64
	Evidence                  json.RawMessage
	Samples                   []Sample
}

type Request struct {
	ID          string
	Allocation  Allocation
	Observation Observation
	History     []Assessment
}

func (r Request) Identity() string {
	return Digest(struct {
		Account     string
		Position    uint64
		Meter, Work string
	}{
		r.Observation.Account, r.Allocation.Position, r.Observation.Meter, r.Observation.Work,
	})
}

func Digest(value any) string {
	raw, _ := json.Marshal(value)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// Work estimates refer only to unfinished work. Sample references are actual
// invocation IDs, not model-supplied usage. Revalidation needs its own rationale.
type WorkEstimate struct {
	Work, Basis                        string
	Calls, InputPerCall, OutputPerCall uint64
	Samples                            []string
}

type Assessment struct {
	Request                              string
	State                                string // advancing, repeated_error, complete, recovery_required
	Evidence                             []string
	Completed                            []string
	Correction, Plan, Recovery           string
	Remaining                            []WorkEstimate
	Margin                               uint64
	MarginBasis, Assumptions, Confidence string
}

type Grant struct {
	Request                  string
	Allocation               Allocation
	Added, Remaining, Margin uint64
	Assessment               Assessment
}

func (r Request) NeedsAssessment() (bool, error) {
	if r.Observation.Used == nil {
		return false, ErrUnknown
	}
	return r.Allocation.Position == 0 || *r.Observation.Used > r.Allocation.Total, nil
}

func Decide(r Request, a Assessment) (Grant, error) {
	g := Grant{Request: r.ID, Allocation: r.Allocation, Assessment: a}
	needed, err := r.NeedsAssessment()
	if err != nil {
		return g, err
	}
	if !needed || r.ID != r.Identity() || a.Request != r.ID || len(a.Evidence) == 0 {
		return g, ErrInvalid
	}
	if err := validateAssessment(a); err != nil {
		return g, err
	}
	g.Allocation.Position++
	g.Allocation.Decision, g.Allocation.Correction = a.State, a.Correction
	g.Allocation.Plan = a.Plan
	g.Allocation.Recovery = a.Recovery
	if a.Correction == "" {
		g.Allocation.Correction = latestCorrection(r.History)
	}
	g.Allocation.SourceRun = r.Observation.Run
	g.Allocation.Event = r.ID
	if r.Observation.Submitted {
		if len(r.Observation.Samples) == 0 {
			return g, ErrInvalid
		}
		g.Allocation.Submission = r.Observation.Samples[len(r.Observation.Samples)-1].Invocation
	} else {
		g.Allocation.Submission = ""
	}
	if a.State == "complete" || a.State == "recovery_required" {
		return g, nil
	}
	g.Remaining, err = Estimate(a, r.Observation.Samples)
	if err != nil {
		return g, err
	}
	g.Margin = a.Margin
	total, err := allocationTotal(*r.Observation.Used, g.Remaining, g.Margin, r.Allocation)
	if err != nil {
		return g, err
	}
	g.Added, g.Allocation.Total = total-r.Allocation.Total, total
	return g, nil
}

func allocationTotal(used, remaining, margin uint64, a Allocation) (uint64, error) {
	total, err := add(used, remaining)
	if err == nil {
		total, err = add(total, margin)
	}
	if err != nil {
		return 0, err
	}
	if ceiling := a.Policy.Maximum; ceiling != nil && total > *ceiling {
		return 0, ErrCeiling
	}
	if total <= a.Total {
		return 0, ErrInvalid
	}
	return total, nil
}

func validateAssessment(a Assessment) error {
	switch a.State {
	case "complete", "recovery_required":
		if len(a.Remaining) != 0 || a.Margin != 0 {
			return ErrInvalid
		}
		if a.State == "recovery_required" && strings.TrimSpace(a.Recovery) == "" {
			return ErrInvalid
		}
	case "advancing", "repeated_error":
		if a.Plan == "" || a.Assumptions == "" || a.Confidence == "" || a.MarginBasis == "" {
			return ErrInvalid
		}
		if a.State == "repeated_error" && strings.TrimSpace(a.Correction) == "" {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

func add(a, b uint64) (uint64, error) {
	if math.MaxUint64-a < b {
		return 0, ErrInvalid
	}
	return a + b, nil
}

// History is the admitted work scope; the cumulative allocation may belong to
// a retired context and is never a fallback source for current instructions.
func latestCorrection(history []Assessment) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Correction != "" {
			return history[i].Correction
		}
	}
	return ""
}
