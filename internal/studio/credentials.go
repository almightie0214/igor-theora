package studio

// CredentialInput owns a copy of write-only bytes. It is never serialized or logged.
// The caller must clear its original input buffer and must not populate it from a
// process environment inherited by Tool children.
type CredentialInput struct{ value []byte }

func NewCredentialInput(value []byte) *CredentialInput {
	return &CredentialInput{value: append([]byte(nil), value...)}
}
func (CredentialInput) String() string                { return "[redacted]" }
func (CredentialInput) GoString() string              { return "[redacted]" }
func (*CredentialInput) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
