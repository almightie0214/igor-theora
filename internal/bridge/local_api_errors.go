package bridge

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Only allowlisted owner reasons cross HTTP. Raw DB/filesystem/provider errors
// may contain credentials or private paths and must not be reflected to clients.
func localAPIError(w http.ResponseWriter, err error, query bool) {
	status, code := localErrorCode(err)
	if query && code == "owner_rejected" {
		status, code = 503, "owner_query_failed"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error     string
		Retryable bool
	}{code, status == 503})
}

func localErrorCode(err error) (int, string) {
	switch {
	case errors.Is(err, errProjectFolder):
		return 409, "project_folder_unavailable"
	case errors.Is(err, errLocalJSON):
		return 400, "invalid_command_json"
	case errors.Is(err, errRunLogScopeChanged):
		return 409, "run_log_scope_changed"
	case errors.Is(err, flow.ErrScopePreviewStale):
		return 409, "scope_preview_stale"
	case errors.Is(err, flow.ErrExecutionControlStale):
		return 409, "execution_control_stale"
	case errors.Is(err, flow.ErrExecutionStartStale):
		return 409, "execution_start_stale"
	case errors.Is(err, flow.ErrExecutionResumeBlocked):
		return 409, "execution_resume_blocked"
	case errors.Is(err, studio.ErrProcessProfileStale):
		return 409, "process_profile_stale"
	case errors.Is(err, ErrPreservedSourceProtected):
		return 409, "preserved_source_protected"
	case errors.Is(err, studio.ErrProcessAuthority), errors.Is(err, flow.ErrExecutionControlAuthority), errors.Is(err, studio.ErrPolicyAuthority):
		return 403, "owner_authority_denied"
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, flow.ErrNotFound):
		return 404, "not_found"
	default:
		return localPersistenceError(err)
	}
}

func localPersistenceError(err error) (int, string) {
	if errors.Is(err, flow.ErrRequirementsStale) {
		return 409, "requirements_changed"
	}
	if errors.Is(err, flow.ErrRequirementsPending) {
		return 409, "requirements_waiting_for_safe_boundary"
	}
	var validation *flow.ValidationError
	if errors.As(err, &validation) {
		return 409, string(validation.Code)
	}
	switch {
	case errors.Is(err, errRoleCatalogChanged):
		return 409, "role_catalog_changed"
	case errors.Is(err, flow.ErrRuntimeUnavailable), errors.Is(err, crew.ErrRuntimeUnavailable), errors.Is(err, studio.ErrUnavailable):
		return 503, "owner_unavailable"
	case errors.Is(err, flow.ErrIdempotencyConflict), errors.Is(err, crew.ErrCommandConflict):
		return 409, "idempotency_conflict"
	case errors.Is(err, flow.ErrRevisionConflict), errors.Is(err, crew.ErrRevisionConflict):
		return 409, "revision_conflict"
	case errors.Is(err, studio.ErrConflict):
		return 409, "studio_conflict"
	default:
		// Owner validation errors are intentionally bounded to a safe rejection code.
		return 409, "owner_rejected"
	}
}
