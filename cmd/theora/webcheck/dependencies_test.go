package webcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebDependencyInventory(t *testing.T) {
	const sample = `"node_modules/sample":{"version":"1.0.0","resolved":"sample.tgz","integrity":"sha512-sample"}`
	const other = `"node_modules/other":{"version":"1.0.0","optional":true,"os":["darwin"],"cpu":["x64"]}`
	const manifest = `{"devDependencies":{"sample":"1.0.0"}}`
	const locked = `{"lockfileVersion":3,"packages":{"":` + manifest + `,` + sample + `,` + other + `}}`
	const installed = `{"lockfileVersion":3,"packages":{` + sample + `}}`
	const pkg = "node_modules/sample/package.json"
	const linuxOther = `"node_modules/other":{"version":"1.0.0","optional":true,"os":"linux","cpu":["any"],"libc":["!musl"]}`
	linuxLocked := strings.Replace(locked, other, linuxOther, 1)
	winLocked := strings.Replace(locked, `"darwin"`, `"win32"`, 1)
	for _, tc := range []struct {
		name, file, change, want string
		host                     npmPlatform
		uncertain                bool
	}{
		{name: "optional for another OS"},
		{name: "optional for another CPU", file: "package-lock.json", change: strings.Replace(winLocked, `"x64"`, `"arm64"`, 1)},
		{name: "current Windows optional required", file: "package-lock.json", change: winLocked, want: "node_modules/other is not installed"},
		{name: "other libc", file: "package-lock.json", change: linuxLocked, host: npmPlatform{OS: "linux", CPU: "x64", Libc: "musl"}},
		{name: "current libc", file: "package-lock.json", change: linuxLocked, host: npmPlatform{OS: "linux", CPU: "x64", Libc: "glibc"}, want: "node_modules/other is not installed"},
		{name: "unknown libc", file: "package-lock.json", change: linuxLocked, host: npmPlatform{OS: "linux", CPU: "x64"}, uncertain: true},
		{name: "unconstrained optional child", file: "package-lock.json", change: strings.Replace(locked, `,"os":["darwin"],"cpu":["x64"]`, "", 1)},
		{name: "changed declaration", file: "package.json", change: `{"devDependencies":{"sample":"2.0.0"}}`, want: "dependencies differ"},
		{name: "changed integrity", file: "package-lock.json", change: strings.Replace(locked, "sha512-sample", "sha512-changed", 1), want: "node_modules/sample differs"},
		{name: "missing installed package", file: pkg, want: "sample"},
		{name: "changed version", file: pkg, change: `{"version":"2.0.0"}`, want: `installed version "2.0.0"`},
		{name: "unexpected inventory", file: "node_modules/.package-lock.json", change: `{"lockfileVersion":3,"packages":{` + sample + `,"node_modules/stray":{"version":"1.0.0"}}}`, want: "node_modules/stray differs"},
		{name: "missing required package", file: "package-lock.json", change: strings.Replace(locked, `"optional":true`, `"optional":false`, 1), want: "node_modules/other is not installed"},
		{name: "malformed lock", file: "package-lock.json", change: "{", want: "read"},
		{name: "null lock", file: "package-lock.json", change: "null", want: "missing npm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			web := t.TempDir()
			files := map[string]string{"package.json": manifest, "package-lock.json": locked,
				"node_modules/.package-lock.json": installed, pkg: `{"version":"1.0.0"}`}
			if tc.file != "" {
				files[tc.file] = tc.change
			}
			writeWebFixture(t, web, files)
			host := tc.host
			if host.OS == "" {
				host = npmPlatform{OS: "win32", CPU: "x64"}
			}
			uncertain, err := checkWebDependencies(web, host)
			if uncertain != tc.uncertain {
				t.Errorf("uncertain %v, want %v", uncertain, tc.uncertain)
			}
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func writeWebFixture(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, value := range files {
		if value == "" {
			continue
		}
		name := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
