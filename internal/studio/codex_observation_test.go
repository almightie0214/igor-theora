package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexCatalogRejectsMalformedEffort(t *testing.T) {
	for _, level := range []string{`{}`, `{"effort":null}`, `{"effort":""}`, `{"effort":" "}`, `{"effort":"medium high"}`, `{"effort":"medium\t"}`, `{"effort":42}`} {
		t.Run(level, func(t *testing.T) {
			ctx := context.Background()
			db, s := openJournal(t, filepath.Join(t.TempDir(), "effort.sqlite"))
			defer db.Close()
			o, r, now := catalogFixture()
			raw := []byte(`{"models":[{"slug":"fixture-alias","supported_reasoning_levels":[` + level + `]}]}`)
			decoded, err := decodeCodexCatalog(raw, o.Revision, o.Scope, now)
			if err == nil {
				t.Error("malformed effort decoded successfully")
			}
			if err := s.recordCatalog(ctx, decoded); err == nil {
				t.Error("malformed decoded observation persisted")
			}
			// Exercise normalized input independently of the wire decoder, including
			// admission of a previously persisted invalid observation.
			var item struct {
				Effort string `json:"effort"`
			}
			if json.Unmarshal([]byte(level), &item) != nil {
				return
			}
			o.Revision = "normalized-invalid"
			o.Models[0].Efforts = []string{item.Effort}
			if err := s.recordCatalog(ctx, o); err == nil {
				t.Error("malformed normalized effort persisted")
			}
			if err := s.recordObservation(ctx, "catalog", o.Revision, o); err != nil {
				t.Fatal(err)
			}
			r.Revision, r.Effort = o.Revision, item.Effort
			if _, err := s.admitCatalog(ctx, r, now, []Capability{Text}); err == nil {
				t.Error("malformed effort admitted")
			}
		})
	}
}

// Synthetic, non-live wire derived from pinned Thrago chat_models.go and
// usage_parse.go; see docs/studio-catalog-observations.md for source revision.
func TestCodexObservationWire(t *testing.T) {
	o, r, now := catalogFixture()
	catalog, err := decodeCodexCatalog([]byte(`{"models":[{"slug":"fixture-alias","auto_compact_token_limit":96000,"supported_reasoning_levels":[{"effort":"medium"}],"service_tiers":[{"id":"priority"}]}]}`), o.Revision, o.Scope, now)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Models[0].Snapshot != "" {
		t.Fatal("invented immutable snapshot")
	}
	if context := catalog.Models[0].Context; context == nil || context.AutoCompact == nil || context.AutoCompactUnit != "tokens" || context.AutoCompactInclusion != contextPagingFinalEnvelope {
		t.Fatal("auto-compact threshold lost its comparable measurement basis", context)
	}
	db, s := openJournal(t, filepath.Join(t.TempDir(), "wire.sqlite"))
	defer db.Close()
	if err = s.recordCatalog(context.Background(), catalog); err != nil {
		t.Fatal(err)
	}
	r.Tier = "priority"
	if _, err = s.admitCatalog(context.Background(), r, now, []Capability{Text}); err != nil {
		t.Fatal(err)
	}
	assertCodexQuotaObservationWire(t, s, o.Scope, now)
	if err := AdmitCodexProfile(CodexProtocol, nil); err == nil {
		t.Fatal("observation activated production")
	}
}

func assertCodexQuotaObservationWire(t *testing.T, s *Store, scope ObservationScope, now time.Time) {
	t.Helper()
	quota, err := decodeCodexQuota([]byte(`{"rate_limit":{"primary_window":{"used_percent":12.5,"limit_window_seconds":18000,"reset_at":1788699600},"secondary_window":{}}}`), "quota-wire", scope, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(quota.Windows) != 2 || quota.Windows[1].UsedPercent != nil || !quota.Windows[1].ResetAt.IsZero() {
		t.Fatal("unknown lost")
	}
	if err = s.recordQuota(context.Background(), quota); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{}`, `{"rate_limit":{"primary_window":{"used_percent":101}}}`, `{"rate_limit":{}} {}`} {
		if _, err = decodeCodexQuota([]byte(raw), "bad", scope, now); err == nil {
			t.Fatalf("invalid accepted: %s", raw)
		}
	}
}
