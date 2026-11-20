//go:build !windows

package codex

import "errors"

// CLISlotCredential is an opaque copy of a generic OS credential.
type CLISlotCredential struct {
	Target      string             `json:"target"`
	User        string             `json:"user"`
	Persist     uint32             `json:"persist"`
	Blob        []byte             `json:"blob"`
	Attributes  []CLISlotAttribute `json:"attributes"`
	Flags       uint32             `json:"flags,omitempty"`
	Comment     string             `json:"comment,omitempty"`
	TargetAlias string             `json:"target_alias,omitempty"`
}

type CLISlotAttribute struct {
	Keyword string `json:"keyword"`
	Flags   uint32 `json:"flags"`
	Value   []byte `json:"value"`
}

const CLISlotSupported = false

func ReadCLISlot(string) (*CLISlotCredential, error) {
	return nil, errors.New("CLI 로그인 칸을 지원하지 않습니다")
}
func WriteCLISlot(*CLISlotCredential) error {
	return errors.New("CLI 로그인 칸을 지원하지 않습니다")
}
func DeleteCLISlot(string) error { return errors.New("CLI 로그인 칸을 지원하지 않습니다") }
func AgyProcessRunning() (bool, error) {
	return false, errors.New("CLI 로그인 칸을 지원하지 않습니다")
}
