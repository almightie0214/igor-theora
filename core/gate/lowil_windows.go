package gate

import (
	"bytes"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

func lowToken() (windows.Token, error) {
	var source, token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE, &source); err != nil {
		return 0, fmt.Errorf("open process token: %w", err)
	}
	defer source.Close()
	access := uint32(windows.TOKEN_QUERY | windows.TOKEN_DUPLICATE | windows.TOKEN_ASSIGN_PRIMARY | windows.TOKEN_ADJUST_DEFAULT)
	if err := windows.DuplicateTokenEx(source, access, nil, windows.SecurityImpersonation, windows.TokenPrimary, &token); err != nil {
		return 0, fmt.Errorf("duplicate process token: %w", err)
	}
	sid, err := windows.StringToSid("S-1-16-4096")
	if err == nil {
		label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
		err = windows.SetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size())
	}
	if err != nil {
		token.Close()
		return 0, fmt.Errorf("set Low token integrity: %w", err)
	}
	return token, nil
}

// LabelLow allows Low integrity processes to write in dir and its descendants.
func LabelLow(dir string) error {
	return setLabel(dir, "S:(ML;OICI;NW;;;LW)")
}

// IsLowLabeled reports the label without changing the directory.
func IsLowLabeled(dir string) (bool, error) {
	current, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.LABEL_SECURITY_INFORMATION)
	if err != nil {
		return false, fmt.Errorf("read mandatory label for %q: %w", dir, err)
	}
	present, _, err := current.SACL()
	if errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sd, err := windows.SecurityDescriptorFromString("S:(ML;OICI;NW;;;LW)")
	if err != nil {
		return false, err
	}
	wanted, _, err := sd.SACL()
	if err != nil {
		return false, err
	}
	return sameLabel(present, wanted)
}

// UnlabelLow removes the mandatory label from dir and its descendants.
func UnlabelLow(dir string) error {
	return setLabel(dir, "S:")
}

// Compare ACEs rather than descriptor flags: Windows adds auto-inheritance
// control bits and may represent an empty label SACL as null.
func sameLabel(a, b *windows.ACL) (bool, error) {
	if a == nil || a.AceCount == 0 {
		return b == nil || b.AceCount == 0, nil
	}
	if b == nil || a.AceCount != b.AceCount {
		return false, nil
	}
	for i := uint32(0); i < uint32(a.AceCount); i++ {
		var left, right *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(a, i, &left); err != nil {
			return false, err
		}
		if err := windows.GetAce(b, i, &right); err != nil {
			return false, err
		}
		if !bytes.Equal(unsafe.Slice((*byte)(unsafe.Pointer(left)), left.Header.AceSize), unsafe.Slice((*byte)(unsafe.Pointer(right)), right.Header.AceSize)) {
			return false, nil
		}
	}
	return true, nil
}

func setLabel(dir, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse mandatory label: %w", err)
	}
	current, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.LABEL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read mandatory label for %q: %w", dir, err)
	}
	sacl, _, err := sd.SACL()
	if err != nil {
		return fmt.Errorf("read requested mandatory label: %w", err)
	}
	present, _, err := current.SACL()
	if err != nil && !errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return fmt.Errorf("read label ACL for %q: %w", dir, err)
	}
	same, err := sameLabel(present, sacl)
	if err != nil {
		return fmt.Errorf("compare mandatory label for %q: %w", dir, err)
	}
	if same {
		return nil
	}
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.LABEL_SECURITY_INFORMATION, nil, nil, nil, sacl)
	if err != nil {
		return fmt.Errorf("set mandatory label for %q: %w", dir, err)
	}
	return nil
}
