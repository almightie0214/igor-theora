package nativeprocess

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

// Explicit inherited handles must briefly be marked inheritable. Serialize
// this window; the Job handles themselves are never inherited.
var creationMu sync.Mutex

func (c *Cmd) create(job windows.Handle, files []*os.File) (windows.ProcessInformation, error) {
	creationMu.Lock()
	defer creationMu.Unlock()
	var pi windows.ProcessInformation
	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return pi, err
	}
	defer attrs.Delete()
	jobs, unlock, err := ChildJobs(c.host, job)
	if err != nil {
		return pi, err
	}
	defer unlock()
	if err = attrs.Update(0x0002000D, unsafe.Pointer(&jobs[0]), uintptr(len(jobs))*unsafe.Sizeof(jobs[0])); err != nil {
		return pi, err
	}
	handles, restore, err := c.inheritedHandles(files)
	if err != nil {
		return pi, err
	}
	defer restore()
	unique := uniqueHandles(handles)
	if err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&unique[0]), uintptr(len(unique))*unsafe.Sizeof(unique[0])); err != nil {
		return pi, err
	}
	si := windows.StartupInfoEx{}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	si.ShowWindow = windows.SW_HIDE
	si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[2]
	si.ProcThreadAttributeList = attrs.List()
	spec, err := c.launchSpec()
	if err != nil {
		return pi, err
	}
	if err = c.ctx.Err(); err != nil {
		return pi, err
	}
	err = windows.CreateProcess(spec.exe, spec.line, nil, nil, true, spec.flags, &spec.env[0], spec.dir, &si.StartupInfo, &pi)
	return pi, err
}
func environment(values []string) ([]uint16, error) {
	var out []uint16
	for _, value := range values {
		encoded, e := windows.UTF16FromString(value)
		if e != nil {
			return nil, e
		}
		out = append(out, encoded...)
	}
	out = append(out, 0)
	if len(out) == 1 {
		out = append(out, 0)
	}
	return out, nil
}

var getHandleInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetHandleInformation")

func getHandleFlags(h windows.Handle, flags *uint32) error {
	result, _, err := getHandleInfo.Call(uintptr(h), uintptr(unsafe.Pointer(flags)))
	if result == 0 {
		return err
	}
	return nil
}

func (c *Cmd) inheritedHandles(files []*os.File) ([]windows.Handle, func(), error) {
	var err error
	flagsBefore := map[windows.Handle]uint32{}
	restore := func() {
		for h, flags := range flagsBefore {
			_ = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, flags)
		}
	}
	handles := make([]windows.Handle, 0, len(files))
	for _, f := range files {
		handles = append(handles, windows.Handle(f.Fd()))
	}
	if c.SysProcAttr != nil {
		if c.SysProcAttr.Token != 0 || c.SysProcAttr.ParentProcess != 0 || c.SysProcAttr.NoInheritHandles {
			return nil, nil, errors.New("unsupported child security attributes")
		}
		for _, h := range c.SysProcAttr.AdditionalInheritedHandles {
			handles = append(handles, windows.Handle(h))
		}
	}
	for _, h := range handles {
		var flags uint32
		if err = getHandleFlags(h, &flags); err != nil {
			restore()
			return nil, nil, err
		}
		if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			restore()
			return nil, nil, err
		}
		if _, seen := flagsBefore[h]; !seen {
			flagsBefore[h] = flags & windows.HANDLE_FLAG_INHERIT
		}
	}
	return handles, restore, nil
}

type launchSpec struct {
	exe, line, dir *uint16
	env            []uint16
	flags          uint32
}

func (c *Cmd) launchSpec() (launchSpec, error) {
	executable, err := filepath.Abs(c.Path)
	if err != nil {
		return launchSpec{}, err
	}
	exe, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return launchSpec{}, err
	}
	args := make([]string, len(c.Args))
	for i, arg := range c.Args {
		args[i] = windows.EscapeArg(arg)
	}
	line, err := windows.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return launchSpec{}, err
	}
	var dir *uint16
	if c.Dir != "" {
		dir, err = windows.UTF16PtrFromString(c.Dir)
		if err != nil {
			return launchSpec{}, err
		}
	}
	env, err := environment(c.Environ())
	if err != nil {
		return launchSpec{}, err
	}
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT | windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_NO_WINDOW)
	if c.SysProcAttr != nil {
		flags |= c.SysProcAttr.CreationFlags
	}
	if flags&windows.CREATE_BREAKAWAY_FROM_JOB != 0 {
		return launchSpec{}, errors.New("child breakaway is forbidden")
	}
	return launchSpec{exe: exe, line: line, dir: dir, env: env, flags: flags}, nil
}

func uniqueHandles(handles []windows.Handle) []windows.Handle {
	seen := map[windows.Handle]bool{}
	result := make([]windows.Handle, 0, len(handles))
	for _, h := range handles {
		if !seen[h] {
			result = append(result, h)
			seen[h] = true
		}
	}
	return result
}
