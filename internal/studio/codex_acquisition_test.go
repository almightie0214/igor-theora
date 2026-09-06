package studio

import "testing"

func TestCodexAcquisitionUnavailable(t *testing.T) {
	if _, err := NewCodexAcquisition(nil); err != ErrUnavailable {
		t.Fatalf("unverified production profile: %v", err)
	}
}

func TestCodexIdentityRejectsUnsigned(t *testing.T) {
	if _, err := verifyCodexIdentity("e30.e30.", nil); err == nil {
		t.Fatal("unsigned identity accepted")
	}
}
