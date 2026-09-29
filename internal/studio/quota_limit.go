package studio

// A rate-limit response triggers a quota query, not proof of quota exhaustion.
func quotaDispatch(e DispatchEvidence) bool {
	if e.OAuth == nil || e.Invocation == nil || e.Invocation.NoDispatch {
		return false
	}
	if e.Status == 429 {
		return true
	}
	h := e.OAuth.HTTPError
	return h != nil && (h.Code == "insufficient_quota" || h.Code == "rate_limit_exceeded")
}
