package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"
)

type CodexObservations struct {
	Catalog CatalogObservation
	Quota   QuotaObservation
}

// ObserveCodex prepares the grant, reads two fixed resources, and atomically
// records their actual credential/configuration binding. It never changes
// account readiness or grants dispatch authority. Call before selection.
func (s *Store) ObserveCodex(ctx context.Context, id AccountID) (CodexObservations, error) {
	a, err := s.Account(ctx, id)
	if err != nil {
		return CodexObservations{}, err
	}
	a, err = s.PrepareCodexGrant(ctx, a, false)
	if err != nil {
		return CodexObservations{}, err
	}
	client := s.codexClient(codexIdentityHTTPClient())
	defer client.CloseIdleConnections()
	return s.observeCodex(ctx, a, client)
}

func (s *Store) observeCodex(ctx context.Context, a AccountSnapshot, client *http.Client) (out CodexObservations, err error) {
	binding, err := s.BindPreparedGrant(ctx, a)
	if err != nil {
		return out, err
	}
	plain, err := s.preparationPayload(ctx, a)
	if err != nil {
		return out, err
	}
	defer clear(plain)
	var payload codexGrantPayload
	if json.Unmarshal(plain, &payload) != nil || !validCodexToken(payload.Access) {
		return out, ErrUnavailable
	}
	var workspace string
	if err = s.db.QueryRowContext(ctx, `SELECT workspace FROM studio_principals WHERE ref=?`, binding.PrincipalRef).Scan(&workspace); err != nil {
		return out, err
	}
	scope := ObservationScope{"openai", "oauth", CodexProfile().Endpoint, binding.PrincipalRef}
	out, err = collectCodexObservations(ctx, client, scope, payload.Access, workspace)
	if err != nil {
		return CodexObservations{}, err
	}
	actual := &ObservationBinding{binding, a.ConfigurationRevision}
	out.Catalog.Binding, out.Quota.Binding = actual, actual
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := validateObservationBinding(ctx, tx, actual); err != nil {
			return err
		}
		for _, item := range []struct {
			kind, revision string
			value          any
		}{
			{"catalog", out.Catalog.Revision, out.Catalog}, {"quota", out.Quota.Revision, out.Quota},
		} {
			raw, err := json.Marshal(item.value)
			if err != nil || len(raw) > 1<<20 {
				return ErrUnavailable
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO studio_observations(kind,revision,evidence) VALUES(?,?,?)`, item.kind, item.revision, raw); err != nil {
				return err
			}
		}
		s.metadataPending |= MetadataAccounts
		return nil
	})
	if err != nil {
		return CodexObservations{}, err
	}
	s.signalAvailability()
	return out, nil
}

func collectCodexObservations(ctx context.Context, client *http.Client, scope ObservationScope, access, workspace string) (out CodexObservations, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	revision, err := newID("codex-observation-")
	if err != nil {
		return out, err
	}
	raw, err := readCodexObservation(ctx, client, codexModelsSource, access, workspace)
	if err != nil {
		return out, err
	}
	out.Catalog, err = decodeCodexCatalog(raw, revision+"-catalog", scope, time.Now().UTC())
	clear(raw)
	if err != nil {
		return out, err
	}
	out.Catalog.Profile = CodexProtocol
	for i := range out.Catalog.Models {
		m := &out.Catalog.Models[i]
		m.Capabilities = codexObservedCapabilities(*m)
	}
	raw, err = readCodexObservation(ctx, client, codexQuotaSource, access, workspace)
	if err != nil {
		return out, err
	}
	defer clear(raw)
	out.Quota, err = decodeCodexQuota(raw, revision+"-quota", scope, time.Now().UTC())
	return out, err
}

func codexObservedCapabilities(m CatalogModel) []Capability {
	if m.InputModalities != nil && !slices.Contains(m.InputModalities, "text") {
		return nil
	}
	// ToolMode controls Codex client exposure, not this adapter's function calls.
	return []Capability{Text, NativeTools}
}

func readCodexObservation(ctx context.Context, client *http.Client, endpoint, access, workspace string) ([]byte, error) {
	if endpoint != codexModelsSource && endpoint != codexQuotaSource {
		return nil, ErrUnavailable
	}
	if !validCodexToken(access) || !validKey(workspace) {
		return nil, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("ChatGPT-Account-ID", workspace)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Originator", "codex_cli_rs")
	req.Header.Set("User-Agent", "codex_cli_rs")
	resp, err := client.Do(req)
	req.Header.Del("Authorization")
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 || resp.StatusCode != http.StatusOK {
		clear(raw)
		return nil, ErrUnavailable
	}
	return raw, nil
}

func validateObservationBinding(ctx context.Context, tx *sql.Tx, binding *ObservationBinding) error {
	if binding == nil {
		return ErrUnavailable
	}
	b := binding.Grant
	a, err := accountAt(ctx, tx, b.Account)
	if err != nil {
		return err
	}
	if !a.Spec.Active || a.ConfigurationRevision != binding.ConfigurationRevision || !sameGrant(a, refreshClaim{Account: b.Account, Generation: b.AuthGeneration, Principal: b.PrincipalRef, Credential: b.CredentialRevision}) {
		return ErrConflict
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_refresh_claims WHERE credential=? AND state='refresh_unknown'`, b.CredentialRevision).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrRefreshUnknown
	}
	return nil
}
