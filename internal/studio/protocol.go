package studio

type InvocationOutcome string

const (
	Completed            InvocationOutcome = "completed"
	OutputLimit          InvocationOutcome = "output_limit"
	Refused              InvocationOutcome = "refused"
	InvalidRequest       InvocationOutcome = "invalid_request"
	AuthenticationFailed InvocationOutcome = "authentication_failed"
	RateLimited          InvocationOutcome = "rate_limited"
	ProviderFailure      InvocationOutcome = "provider_failure"
	EffectUnknown        InvocationOutcome = "effect_unknown"
	ProtocolUnknown      InvocationOutcome = "protocol_unknown"
)
