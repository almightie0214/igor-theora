package studio

// CodexProfileRevision identifies source-observed wire facts, not live authorization.
const CodexProfileRevision = "codex-oauth-profile-v1"

// ProfileSupport distinguishes missing evidence from an explicitly excluded feature.
// Observed means reference-source support, never implemented Theora support.
type ProfileSupport string

const (
	ProfileUnknown     ProfileSupport = "unknown"
	ProfileUnsupported ProfileSupport = "unsupported"
	ProfileObserved    ProfileSupport = "observed"
	ProfileSupported   ProfileSupport = "supported"
)

// CodexSupportProfile is a detached inspection snapshot, not transport configuration.
// No executor accepts this value or caller-supplied endpoints/headers as authority.
// See docs/studio-codex-profile.md for evidence and activation prerequisites.
type CodexSupportProfile struct {
	Revision          string
	ReferenceRevision string
	Observation       string
	Issuer            string
	ClientID          string
	Authorize         string
	Token             string
	Redirect          string
	Scopes            []string
	Endpoint          string
	Headers           map[string]string
	Features          map[string]ProfileSupport
}

// CodexProfile returns fresh collections so inspection cannot mutate authority.
// Registered use of this client/redirect by Theora remains unknown.
func CodexProfile() CodexSupportProfile {
	return CodexSupportProfile{
		Revision:          CodexProfileRevision,
		ReferenceRevision: "78d8d064ebd34e62e99d9e6adbe1a50cb385ca11",
		Observation:       "2026-09-06; local pinned source inspection; no login or HTTP",
		Issuer:            "https://auth.openai.com",
		ClientID:          "app_EMoamEEZ73f0CkXaXp7hrann",
		Authorize:         "https://auth.openai.com/oauth/authorize",
		Token:             "https://auth.openai.com/oauth/token",
		Redirect:          "http://localhost:1455/auth/callback",
		Scopes:            []string{"openid", "profile", "email", "offline_access", "api.connectors.read", "api.connectors.invoke"},
		Endpoint:          "https://chatgpt.com/backend-api/codex/responses",
		Headers: map[string]string{
			"Authorization":      "Bearer <protected access token>",
			"ChatGPT-Account-ID": "<verified workspace>",
			"Content-Type":       "application/json", "Accept": "text/event-stream",
			"Originator": "codex_cli_rs", "User-Agent": "codex_cli_rs",
			"OpenAI-Beta": "responses=experimental", "Session_ID": "<invocation-scoped opaque ID>",
		},
		Features: map[string]ProfileSupport{
			"text": ProfileObserved, "native_tools": ProfileObserved,
			"terminal": ProfileObserved, "usage": ProfileObserved,
			"model": ProfileUnknown, "effort": ProfileUnknown, "tier": ProfileUnknown,
			"output_bound": ProfileUnknown, "actual_cost": ProfileUnknown,
			"client_registration": ProfileUnknown, "nonce": ProfileUnknown,
			"jwks_allowlist": ProfileUnknown, "refresh_rotation": ProfileUnknown,
			"revoke": ProfileUnknown, "quota_scope": ProfileUnknown,
			"parallel_tools": ProfileUnsupported, "text_tool_fallback": ProfileUnsupported,
			"proxy_inheritance": ProfileUnsupported, "redirect_following": ProfileUnsupported,
			"transport_replay": ProfileUnsupported, "production": ProfileUnsupported,
		},
	}
}

// AdmitCodexProfile fails closed until verified grant, catalog, codec, meter and
// bounded transport are composed. Empty requirements never enable production.
// Unknown hard output/cost bounds cannot be satisfied by local stream cancellation.
func AdmitCodexProfile(revision string, required []string) error {
	profile := CodexProfile()
	if revision != profile.Revision {
		return ErrUnavailable
	}
	for _, feature := range required {
		if profile.Features[feature] != ProfileSupported {
			return ErrUnavailable
		}
	}
	return ErrUnavailable
}
