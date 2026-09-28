package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"
)

// QuotaWindow is subscription observation, never concurrency headroom or cost.
// Nil UsedPercent and zero ResetAt preserve independently unreported dimensions.
type QuotaWindow struct {
	Name        string
	Duration    time.Duration
	ResetAt     time.Time
	UsedPercent *float64
}
type QuotaObservation struct {
	Revision   string
	Scope      ObservationScope
	Source     string
	ObservedAt time.Time
	Windows    []QuotaWindow
	Binding    *ObservationBinding `json:",omitempty"`
}
type QuotaProjection struct {
	Observation QuotaObservation
	Windows     []QuotaWindow
	Known       bool
}

// canonicalQuotaGroup deliberately excludes local account/display aliases and
// subject: accounts sharing a verified workspace must not multiply its capacity.
func canonicalQuotaGroup(provider, issuer, workspace string) string {
	raw, _ := json.Marshal([]string{provider, issuer, workspace})
	sum := sha256.Sum256(raw)
	return "oauth-quota-" + hex.EncodeToString(sum[:])
}

func (s *Store) recordQuota(ctx context.Context, q QuotaObservation) error {
	if !validObservationScope(q.Scope) || q.Source != codexQuotaSource || q.ObservedAt.IsZero() {
		return ErrUnavailable
	}
	if !validKey(q.Revision) || len(q.Windows) > 16 {
		return ErrConflict
	}
	seen := map[string]bool{}
	for _, w := range q.Windows {
		if !validKey(w.Name) || seen[w.Name] || w.Duration < 0 {
			return ErrConflict
		}
		seen[w.Name] = true
		if !validUsedPercent(w.UsedPercent) {
			return ErrConflict
		}
	}
	return s.recordObservation(ctx, "quota", q.Revision, q)
}

func validUsedPercent(p *float64) bool {
	return p == nil || (!math.IsNaN(*p) && !math.IsInf(*p, 0) && *p >= 0 && *p <= 100)
}

// quotaProjection cannot call Flow Reserve/Settle or synthesize available slots.
// Reset passing makes the observation unknown; it never predicts replenishment.
func (s *Store) quotaProjection(ctx context.Context, revision string, scope ObservationScope, now time.Time) (QuotaProjection, error) {
	var q QuotaObservation
	if err := s.readObservation(ctx, "quota", revision, &q); err != nil {
		return QuotaProjection{}, err
	}
	if q.Scope != scope {
		return QuotaProjection{}, ErrUnavailable
	}
	known := !q.ObservedAt.IsZero() && !q.ObservedAt.After(now) && len(q.Windows) > 0
	for _, w := range q.Windows {
		if w.UsedPercent == nil || w.Duration == 0 || w.ResetAt.IsZero() || !now.Before(w.ResetAt) {
			known = false
		}
	}
	return QuotaProjection{q, q.Windows, known}, nil
}
