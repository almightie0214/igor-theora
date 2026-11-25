//theora:reads docs/brand/logo/icon-*.png

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
)

type appInstallCase struct {
	name, home, candidate, failure string
	atHome                         bool
	code, signals, launches        int
	wantHome, wantCandidate        string
}

func TestAppInstall(t *testing.T) {
	for _, tc := range []appInstallCase{
		{name: "first install", launches: 1, wantHome: "a"},
		{name: "home launcher", atHome: true, home: "a", wantHome: "a"},
		{name: "same revision", home: "a", candidate: "c", launches: 1, wantHome: "a", wantCandidate: "c"},
		{name: "publish revision", home: "b", launches: 1, signals: 1, wantHome: "b", wantCandidate: "a"},
		{name: "already published", home: "b", candidate: "a", launches: 1, signals: 1, wantHome: "b", wantCandidate: "a"},
		{name: "replace candidate", home: "b", candidate: "c", launches: 1, signals: 1, wantHome: "b", wantCandidate: "a"},
		{name: "engine off", home: "b", failure: "wake", launches: 1, signals: 1, wantHome: "b", wantCandidate: "a"},
		{name: "invalid copy", home: "b", candidate: "c", failure: "revision", code: 1, wantHome: "b", wantCandidate: "c"},
		{name: "first copy invalid", failure: "revision", code: 1},
		{name: "copy query failure", home: "b", candidate: "c", failure: "query", code: 1, wantHome: "b", wantCandidate: "c"},
		{name: "home query failure", home: "b", candidate: "c", failure: "home query", code: 1, wantHome: "b", wantCandidate: "c"},
		{name: "signal failure", home: "b", failure: "signal", signals: 1, code: 1, wantHome: "b", wantCandidate: "a"},
		{name: "shortcut failure", failure: "shortcut", launches: 1, wantHome: "a"},
		{name: "home launch failure", home: "a", failure: "launch", launches: 1, code: 1, wantHome: "a"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkAppInstall(t, tc) })
	}
	t.Run("linked home launcher", checkAppInstallLinkedHome)
	t.Run("serial publishers", checkAppInstallConcurrent)
	t.Run("held binary lock", checkAppInstallLock)
	t.Run("shortcuts", checkAppInstallShortcuts)
	t.Run("icons", checkAppInstallIcons)
}

func checkAppInstallLinkedHome(t *testing.T) {
	f := newAppLaunchFixture(t, appLaunchCase{binary: "same", state: "running"})
	linkedHome := t.TempDir()
	physicalHome, err := gitops.PhysicalPath(linkedHome)
	if err != nil {
		t.Fatalf("resolve temporary home %q: %v", linkedHome, err)
	}
	if strings.EqualFold(linkedHome, physicalHome) {
		linkedHome = filepath.Join(t.TempDir(), "home")
		if !projectLink(t, physicalHome, linkedHome) {
			t.Skip("OS does not permit directory symlink creation")
		}
	}
	t.Setenv("HOME", linkedHome)
	t.Setenv("USERPROFILE", linkedHome)
	home, err := config.HomeDir()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(home, "theora.exe")
	writeAppInstallImage(t, binary, "a")
	self, err := gitops.PhysicalPath(binary)
	if err != nil {
		t.Fatal(err)
	}
	f.binary = self
	f.opts.binary = func() (string, error) { return self, nil }
	opts := appInstallFixture(binary)
	versions, handoffs := 0, 0
	opts.revision = func(ctx context.Context, path string) (string, error) {
		versions++
		return readCandidateFixture(ctx, path)
	}
	opts.launch = func(string, []string) error { handoffs++; return nil }
	f.opts.install = func(ctx context.Context, self string) (string, error) { return appInstall(ctx, self, opts) }
	var stderr bytes.Buffer
	code := appLaunch(contractContext(t), "unused", &stderr, f.opts)
	if code != 0 || handoffs != 0 || versions != 0 || f.windows != 1 || f.reads != 1 || f.starts != 0 {
		t.Fatalf("linked home startup: code=%d handoffs=%d versions=%d windows=%d reads=%d starts=%d stderr=%s", code, handoffs, versions, f.windows, f.reads, f.starts, stderr.String())
	}
	checkAppInstallResults(t, appInstallCase{atHome: true, home: "a", wantHome: "a"}, binary, 0, 0, 1)
}

func appInstallImage(head string) string {
	if head == "" {
		return ""
	}
	return strings.Repeat("binary payload ", 1000) + "theora " + strings.Repeat(head, 40)
}

func writeAppInstallImage(t *testing.T, path, head string) {
	if head == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(appInstallImage(head)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
}

func appInstallFixture(binary string) appInstallOptions {
	return appInstallOptions{
		binary: binary, current: strings.Repeat("a", 40), revision: readCandidateFixture,
		signal:    func(string, string) error { return nil },
		wake:      func(context.Context, string) error { return nil },
		shortcuts: func(context.Context, string) error { return nil },
		warn:      func(error) {}, launch: func(string, []string) error { return nil },
	}
}

func checkAppInstall(t *testing.T, tc appInstallCase) {
	f := newAppLaunchFixture(t, appLaunchCase{state: "running"})
	binary := filepath.Join(t.TempDir(), ".theora", "theora.exe")
	self := f.binary
	if tc.atHome {
		self = binary
	}
	f.binary = self
	writeAppInstallImage(t, self, "a")
	writeAppInstallImage(t, binary, tc.home)
	writeAppInstallImage(t, binary+".new", tc.candidate)
	opts := appInstallFixture(binary)
	var signals, wakes, launches, warnings, shortcuts int
	opts.revision = func(ctx context.Context, path string) (string, error) {
		if path == binary+".install" {
			checkAppInstallLocked(t, binary)
			if tc.failure == "query" {
				return "", errors.New("copy query diagnostic")
			}
			if tc.failure == "revision" {
				return strings.Repeat("d", 40), nil
			}
		}
		if tc.failure == "home query" && path == binary {
			return "", &os.PathError{Op: "version", Path: path, Err: os.ErrNotExist}
		}
		return readCandidateFixture(ctx, path)
	}
	opts.signal = func(root, name string) error {
		signals++
		if root != filepath.Dir(filepath.Dir(binary)) || name != "replace" {
			t.Fatalf("signal target: %s %s", root, name)
		}
		checkAppInstallUnlocked(t, binary)
		if tc.failure == "signal" {
			return errors.New("signal diagnostic")
		}
		return nil
	}
	opts.wake = func(context.Context, string) error {
		wakes++
		if tc.failure == "wake" {
			return errors.New("engine is off")
		}
		return nil
	}
	opts.shortcuts = func(_ context.Context, target string) error {
		shortcuts++
		if target != binary {
			t.Fatalf("shortcut target: %s", target)
		}
		if tc.failure == "shortcut" {
			return errors.New("shortcut diagnostic")
		}
		return nil
	}
	opts.warn = func(err error) { warnings++ }
	opts.launch = func(target string, args []string) error {
		launches++
		if target != binary || len(args) != 0 {
			t.Fatalf("home launch: %s %q", target, args)
		}
		if tc.failure == "launch" {
			return errors.New("launch diagnostic")
		}
		return nil
	}
	f.opts.binary = func() (string, error) { return self, nil }
	f.opts.install = func(ctx context.Context, self string) (string, error) { return appInstall(ctx, self, opts) }
	var stderr bytes.Buffer
	code := appLaunch(contractContext(t), "unused", &stderr, f.opts)
	if code != tc.code || signals != tc.signals || launches != tc.launches {
		t.Fatalf("code=%d signal=%d launch=%d stderr=%s", code, signals, launches, stderr.String())
	}
	checkAppInstallResults(t, tc, binary, wakes, warnings, shortcuts)
	if (code == 1) != (len(f.notices) == 1) {
		t.Fatalf("failure notices: %q", f.notices)
	}
	wantWindows := 0
	if tc.atHome {
		wantWindows = 1
	}
	if f.windows != wantWindows || f.starts != 0 || f.launches != 0 {
		t.Fatalf("startup after handoff/failure: %+v", f)
	}
}

func checkAppInstallFiles(t *testing.T, tc appInstallCase, binary string) {
	for path, head := range map[string]string{binary: tc.wantHome, binary + ".new": tc.wantCandidate} {
		data, err := os.ReadFile(path)
		if head == "" {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected file %s: %v", path, err)
			}
		} else if err != nil || string(data) != appInstallImage(head) {
			t.Fatalf("file %s is incomplete or wrong: %v", path, err)
		}
	}
	if _, err := os.Lstat(binary + ".install"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary copy remains: %v", err)
	}
}

func checkAppInstallResults(t *testing.T, tc appInstallCase, binary string, wakes, warnings, shortcuts int) {
	checkAppInstallFiles(t, tc, binary)
	wantWakes := tc.signals
	if tc.failure == "signal" {
		wantWakes = 0
	}
	if wakes != wantWakes || (warnings == 1) != (tc.failure == "shortcut") {
		t.Fatalf("wakes=%d warnings=%d", wakes, warnings)
	}
	if tc.code == 0 && shortcuts != 1 {
		t.Fatalf("shortcut attempts=%d", shortcuts)
	}
	if tc.home != "" {
		checkAppInstallUnchanged(t, binary)
	}
	if tc.candidate != "" && tc.candidate == tc.wantCandidate {
		checkAppInstallUnchanged(t, binary+".new")
	}
	if tc.home == "a" || tc.atHome {
		if _, err := os.Lstat(binary + ".lock"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unchanged install touched lock: %v", err)
		}
	}
}

func checkAppInstallUnchanged(t *testing.T, path string) {
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(time.Unix(1, 0)) {
		t.Fatalf("file was rewritten: %s (%v)", path, err)
	}
}

func checkAppInstallLocked(t *testing.T, binary string) {
	release, acquired, err := codex.TryLockFile(binary + ".lock")
	if acquired {
		_ = release()
	}
	if acquired || err != nil {
		t.Errorf("publication does not own binary lock: acquired=%v err=%v", acquired, err)
	}
}

func checkAppInstallUnlocked(t *testing.T, binary string) {
	release, acquired, err := codex.TryLockFile(binary + ".lock")
	if !acquired || err != nil {
		t.Fatalf("notification holds binary lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

// Done is consulted when an OS lock contender enters its cancelable wait.
type appInstallWait struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *appInstallWait) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func checkAppInstallLock(t *testing.T) {
	ctx := contractContext(t)
	binary, self := filepath.Join(t.TempDir(), "theora.exe"), filepath.Join(t.TempDir(), "download.exe")
	writeAppInstallImage(t, binary, "b")
	writeAppInstallImage(t, self, "a")
	release, err := codex.LockFile(ctx, binary+".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			_ = release()
		}
	}()
	wait := &appInstallWait{Context: ctx, waiting: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- publishAppBinary(wait, self, appInstallFixture(binary)) }()
	select {
	case <-wait.waiting:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := os.Stat(binary + ".new"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published under another owner's lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release = nil
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	data, err := os.ReadFile(binary + ".new")
	if err != nil || string(data) != appInstallImage("a") {
		t.Fatalf("publication after lock release: %v", err)
	}
}

func checkAppInstallConcurrent(t *testing.T) {
	ctx := contractContext(t)
	binary := filepath.Join(t.TempDir(), "theora.exe")
	first, second := filepath.Join(t.TempDir(), "first.exe"), filepath.Join(t.TempDir(), "second.exe")
	writeAppInstallImage(t, binary, "b")
	writeAppInstallImage(t, first, "a")
	writeAppInstallImage(t, second, "c")
	entered, proceed := make(chan struct{}), make(chan struct{})
	opts := appInstallFixture(binary)
	opts.revision = func(ctx context.Context, path string) (string, error) {
		if path == binary+".install" {
			close(entered)
			select {
			case <-proceed:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return readCandidateFixture(ctx, path)
	}
	done := make(chan error, 2)
	go func() { done <- publishAppBinary(ctx, first, opts) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	wait := &appInstallWait{Context: ctx, waiting: make(chan struct{})}
	other := appInstallFixture(binary)
	other.current = strings.Repeat("c", 40)
	go func() { done <- publishAppBinary(wait, second, other) }()
	select {
	case <-wait.waiting:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	data, err := os.ReadFile(binary + ".install")
	if err != nil || string(data) != appInstallImage("a") {
		t.Fatalf("second writer modified staged copy: %v", err)
	}
	close(proceed)
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	data, err = os.ReadFile(binary + ".new")
	if err != nil || string(data) != appInstallImage("c") {
		t.Fatalf("last candidate incomplete: %v", err)
	}
	checkAppInstallUnchanged(t, binary)
}

func checkAppInstallShortcuts(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "create and retain", true: "continue after failure"}[fail], func(t *testing.T) {
			home := t.TempDir()
			binary := filepath.Join(home, "theora.exe")
			folders := []string{filepath.Join(home, "Programs"), filepath.Join(home, "Desktop")}
			if err := os.WriteFile(filepath.Join(home, "theora.ico"), []byte("older logo"), 0600); err != nil {
				t.Fatal(err)
			}
			calls := 0
			create := func(_ context.Context, path, target, icon string) error {
				calls++
				if target != binary || icon != filepath.Join(home, "theora.ico") {
					t.Fatalf("shortcut target=%s icon=%s", target, icon)
				}
				if fail {
					return errors.New("shortcut denied")
				}
				return os.WriteFile(path, []byte("user shortcut"), 0600)
			}
			err := appShortcuts(contractContext(t), binary, folders, create)
			if (err != nil) != fail || calls != 2 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			if fail {
				return
			}
			if err := appShortcuts(contractContext(t), binary, folders, create); err != nil || calls != 2 {
				t.Fatalf("existing shortcuts replaced: calls=%d err=%v", calls, err)
			}
			for _, folder := range folders {
				data, err := os.ReadFile(filepath.Join(folder, "Theora.lnk"))
				if err != nil || string(data) != "user shortcut" {
					t.Fatalf("shortcut changed: %s %v", data, err)
				}
			}
			data, err := os.ReadFile(filepath.Join(home, "theora.ico"))
			want, iconErr := appICO()
			if err != nil || iconErr != nil || !bytes.Equal(data, want) {
				t.Fatalf("shortcut ICO: %v %v", err, iconErr)
			}
		})
	}
}

func checkAppInstallIcons(t *testing.T) {
	for _, size := range appIconSizes {
		data, err := appIcon(size)
		if err != nil {
			t.Fatal(err)
		}
		brand, err := os.ReadFile(filepath.Join(repoRoot(), "docs", "brand", "logo", fmt.Sprintf("icon-%d.png", size)))
		if err != nil || !bytes.Equal(data, brand) {
			t.Fatalf("icon %d differs from docs/brand/logo: %v", size, err)
		}
		picture, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if picture.Bounds().Dx() != size || picture.Bounds().Dy() != size {
			t.Fatalf("icon size %d: %v", size, picture.Bounds())
		}
	}
	if _, err := appIcon(100); err == nil {
		t.Fatal("unsupported icon size returned a PNG")
	}
	checkAppInstallICO(t)
}

func checkAppInstallICO(t *testing.T) {
	ico, err := appICO()
	if err != nil {
		t.Fatal(err)
	}
	get16 := binary.LittleEndian.Uint16
	count := len(appICOSizes)
	if len(ico) < 6+16*count || get16(ico) != 0 || get16(ico[2:]) != 1 || int(get16(ico[4:])) != count {
		t.Fatalf("invalid ICO header: %x", ico[:6])
	}
	end := uint32(6 + 16*count)
	for i, size := range appICOSizes {
		end += checkAppInstallICOEntry(t, ico, ico[6+16*i:], size, end)
	}
	if end != uint32(len(ico)) {
		t.Fatalf("ICO has %d trailing bytes", len(ico)-int(end))
	}
}

// checkAppInstallICOEntry checks one directory entry and the PNG it points at, returning its length.
func checkAppInstallICOEntry(t *testing.T, ico, entry []byte, size int, offset uint32) uint32 {
	get16, get32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	width := int(entry[0])
	if width == 0 {
		width = 256
	}
	length := get32(entry[8:])
	if width != size || entry[1] != entry[0] || get16(entry[4:]) != 1 || get16(entry[6:]) != 32 || get32(entry[12:]) != offset {
		t.Fatalf("ICO entry %d: %x", size, entry[:16])
	}
	want, err := appIcon(size)
	if err != nil || !bytes.Equal(ico[offset:offset+length], want) {
		t.Fatalf("ICO entry %d differs from appIcon: %v", size, err)
	}
	return length
}
