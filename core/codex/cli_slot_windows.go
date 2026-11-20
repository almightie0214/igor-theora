//go:build windows

package codex

import (
	"errors"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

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

const CLISlotSupported = true

type slotAttribute struct {
	keyword *uint16
	flags   uint32
	size    uint32
	value   *byte
}

type slotCredential struct {
	flags, kind     uint32
	target, comment *uint16
	written         syscall.Filetime
	size            uint32
	blob            *byte
	persist, count  uint32
	attributes      *slotAttribute
	alias, user     *uint16
}

func slotText(p *uint16) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

func ReadCLISlot(target string) (*CLISlotCredential, error) {
	name, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return nil, errors.New("invalid CLI credential target")
	}
	dll := syscall.NewLazyDLL("advapi32.dll")
	if err := dll.Load(); err != nil {
		return nil, err
	}
	defer syscall.FreeLibrary(syscall.Handle(dll.Handle()))
	var raw *slotCredential
	ok, _, callErr := dll.NewProc("CredReadW").Call(uintptr(unsafe.Pointer(name)), 1, 0, uintptr(unsafe.Pointer(&raw)))
	runtime.KeepAlive(name)
	if ok == 0 {
		if errors.Is(callErr, syscall.Errno(1168)) {
			return nil, nil
		}
		return nil, errors.New("cannot read CLI credential")
	}
	defer dll.NewProc("CredFree").Call(uintptr(unsafe.Pointer(raw)))
	cred := &CLISlotCredential{Target: slotText(raw.target), User: slotText(raw.user), Persist: raw.persist, Blob: append([]byte(nil), unsafe.Slice(raw.blob, raw.size)...), Flags: raw.flags, Comment: slotText(raw.comment), TargetAlias: slotText(raw.alias)}
	for _, attr := range unsafe.Slice(raw.attributes, raw.count) {
		cred.Attributes = append(cred.Attributes, CLISlotAttribute{Keyword: slotText(attr.keyword), Flags: attr.flags, Value: append([]byte(nil), unsafe.Slice(attr.value, attr.size)...)})
	}
	return cred, nil
}

func WriteCLISlot(cred *CLISlotCredential) error {
	if cred == nil {
		return errors.New("missing CLI credential")
	}
	values := []string{cred.Target, cred.User, cred.Comment, cred.TargetAlias}
	text := make([]*uint16, len(values))
	for i, value := range values {
		p, err := syscall.UTF16PtrFromString(value)
		if err != nil {
			return errors.New("invalid CLI credential text")
		}
		text[i] = p
	}
	attrs := make([]slotAttribute, len(cred.Attributes))
	for i, attr := range cred.Attributes {
		keyword, err := syscall.UTF16PtrFromString(attr.Keyword)
		if err != nil {
			return errors.New("invalid CLI credential attribute")
		}
		attrs[i] = slotAttribute{keyword: keyword, flags: attr.Flags, size: uint32(len(attr.Value)), value: unsafe.SliceData(attr.Value)}
	}
	raw := slotCredential{flags: cred.Flags, kind: 1, target: text[0], user: text[1], comment: text[2], alias: text[3], persist: cred.Persist, size: uint32(len(cred.Blob)), blob: unsafe.SliceData(cred.Blob), count: uint32(len(attrs)), attributes: unsafe.SliceData(attrs)}
	dll := syscall.NewLazyDLL("advapi32.dll")
	if err := dll.Load(); err != nil {
		return err
	}
	defer syscall.FreeLibrary(syscall.Handle(dll.Handle()))
	ok, _, _ := dll.NewProc("CredWriteW").Call(uintptr(unsafe.Pointer(&raw)), 0)
	runtime.KeepAlive(text)
	runtime.KeepAlive(attrs)
	runtime.KeepAlive(cred)
	if ok == 0 {
		return errors.New("cannot write CLI credential")
	}
	return nil
}

func DeleteCLISlot(target string) error {
	name, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return errors.New("invalid CLI credential target")
	}
	dll := syscall.NewLazyDLL("advapi32.dll")
	if err := dll.Load(); err != nil {
		return err
	}
	defer syscall.FreeLibrary(syscall.Handle(dll.Handle()))
	ok, _, callErr := dll.NewProc("CredDeleteW").Call(uintptr(unsafe.Pointer(name)), 1, 0)
	runtime.KeepAlive(name)
	if ok == 0 && !errors.Is(callErr, syscall.Errno(1168)) {
		return errors.New("cannot delete CLI credential")
	}
	return nil
}

func AgyProcessRunning() (bool, error) {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer syscall.CloseHandle(snapshot)
	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	err = syscall.Process32First(snapshot, &entry)
	for err == nil {
		if strings.EqualFold(syscall.UTF16ToString(entry.ExeFile[:]), "agy.exe") {
			return true, nil
		}
		err = syscall.Process32Next(snapshot, &entry)
	}
	if errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}
