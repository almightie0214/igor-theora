package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGoBuildArgs(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "source tree")
	other := filepath.Join(root, "other")
	second := filepath.Join(root, "second source tree")
	for _, dir := range []string{root, other, second, filepath.Join(root, "core", "config")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for dir, module := range map[string]string{root: "github.com/almightie0214/igor-theora", second: "github.com/almightie0214/igor-theora", other: "example.org/other"} {
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+module+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	second = filepath.Join(root, "second source tree")
	link := `-X "github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=` + root + `"`
	settings := filepath.Join(base, "go-env")
	if err := os.WriteFile(settings, []byte("GOFLAGS=-race '-ldflags=-w'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := goBuildRows(root, other, second, link, settings)
	cases = append(cases, goModuleRows(t, root)...)
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			raw := append([]string(nil), test.argv...)
			env := test.env
			if env == nil {
				env = []string{"GOENV=off"}
			}
			got, err := GoBuildArgs(test.dir, test.argv, env)
			if (err != nil) != test.fail {
				t.Fatalf("GoBuildArgs error = %v, want failure %v", err, test.fail)
			}
			if !reflect.DeepEqual(raw, test.argv) {
				t.Fatalf("declaration changed: %q -> %q", raw, test.argv)
			}
			if test.fail {
				return
			}
			want := test.want
			if want == nil {
				want = raw
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("argv = %q, want %q", got, want)
			}
			again, err := GoBuildArgs(test.dir, got, env)
			if err != nil || !reflect.DeepEqual(again, got) {
				t.Fatalf("second preparation = %q, %v; first %q", again, err, got)
			}
		})
	}
	data, err := os.ReadFile(settings)
	if err != nil || string(data) != "GOFLAGS=-race '-ldflags=-w'\n" {
		t.Fatalf("saved Go settings changed: %q, %v", data, err)
	}
	t.Run("platform default settings", func(t *testing.T) {
		home := t.TempDir()
		for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
			t.Setenv(key, home)
		}
		t.Setenv("GOENV", "")
		t.Setenv("GOFLAGS", "")
		dir, err := os.UserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "go"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go", "env"), []byte("GOFLAGS=-trimpath=false\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := GoBuildArgs(root, []string{"go", "test", "./..."}, os.Environ()); err == nil {
			t.Fatal("default saved Go options were ignored")
		}
		if err := os.WriteFile(filepath.Join(dir, "go", "env"), []byte("GOFLAGS=-export\n"), 0600); err != nil {
			t.Fatal(err)
		}
		argv := []string{"go", "list", "-f", "{{.Export}}", "./core/config"}
		want := []string{"go", "list", "-trimpath", "-ldflags=" + link, "-f", "{{.Export}}", "./core/config"}
		for _, test := range []goBuildRow{
			{name: "saved list enabled", argv: argv, want: want},
			{name: "saved list disabled", argv: []string{"go", "list", "-export=false", "./core/config"}, want: []string{"go", "list", "-export=false", "./core/config"}},
		} {
			got, err := GoBuildArgs(root, test.argv, os.Environ())
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("%s: argv = %q, error = %v; want %q", test.name, got, err, test.want)
			}
		}
	})
}

// goModuleRows covers go.mod contents that decide whether a directory is the Theora module.
func goModuleRows(t *testing.T, root string) []goBuildRow {
	var rows []goBuildRow
	for _, tc := range []struct {
		name, content string
		match         bool
	}{
		{"quoted module", "module \"github.com/almightie0214/igor-theora\"\n", true},
		{"module line missing", "go 1.24\n", false},
	} {
		dir := filepath.Join(root, strings.ReplaceAll(tc.name, " ", "-"))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(tc.content), 0600); err != nil {
			t.Fatal(err)
		}
		row := goBuildRow{name: tc.name, dir: dir, argv: []string{"go", "build", "./..."}}
		if tc.match {
			row.want = []string{"go", "build", "-trimpath", "-ldflags=-X \"github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=" + dir + "\"", "./..."}
		}
		rows = append(rows, row)
	}
	return rows
}

type goBuildRow struct {
	name string
	dir  string
	argv []string
	env  []string
	want []string
	fail bool
}

func goBuildRows(root, other, second, link, settings string) []goBuildRow {
	secondLink := `-X "github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=` + second + `"`
	rows := []goBuildRow{
		{name: "non-Go", dir: root, argv: []string{"node", "build"}},
		{name: "other module", dir: other, argv: []string{"go", "build", "./..."}},
		{name: "Go env", dir: root, argv: []string{"go", "env", "GOFLAGS"}},
		{name: "Go version", dir: root, argv: []string{"go", "version"}},
		{name: "list without compilation", dir: root, argv: []string{"go", "list", "-deps", "./..."}},
		{name: "list format is not flag", dir: root, argv: []string{"go", "list", "-f", "-export", "./..."}},
		{name: "list disabled export", dir: root, argv: []string{"go", "list", "-export", "-export=false", "./..."}},
		{name: "list inherited export", dir: root, argv: []string{"go", "list", "-f", "{{.Export}}", "./core/config"}, env: []string{"GOENV=off", "GOFLAGS=-export"}, want: []string{"go", "list", "-trimpath", "-ldflags=" + link, "-f", "{{.Export}}", "./core/config"}},
		{name: "list inherited compiled", dir: root, argv: []string{"go", "list", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-compiled=true"}, want: []string{"go", "list", "-trimpath", "-ldflags=" + link, "./..."}},
		{name: "list disables inherited compilation", dir: root, argv: []string{"go", "list", "-export=false", "-compiled=false", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-export -compiled -trimpath=false '-ldflags=-X github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=wrong'"}},
		{name: "list disables only export", dir: root, argv: []string{"go", "list", "-export=false", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-export -compiled"}, want: []string{"go", "list", "-trimpath", "-ldflags=" + link, "-export=false", "./..."}},
		{name: "list inherited compilation conflict", dir: root, argv: []string{"go", "list", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-compiled -trimpath=false"}, fail: true},
		{name: "list explicitly enables compilation", dir: root, argv: []string{"go", "list", "-export", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-export=false"}, want: []string{"go", "list", "-trimpath", "-ldflags=" + link, "-export", "./..."}},
		{name: "subdirectory root", dir: filepath.Join(root, "core", "config"), argv: []string{"go", "test", "-run", "-ldflags", "-count=1", "-timeout=45m", "-race", "-tags", "one,two", "./..."}, want: []string{"go", "test", "-trimpath", "-ldflags=" + link, "-run", "-ldflags", "-count=1", "-timeout=45m", "-race", "-tags", "one,two", "./..."}},
		{name: "C split", dir: other, argv: []string{"go", "-C", root, "build", "-o", "binary path", "./cmd/theora"}, want: []string{"go", "-C", root, "build", "-trimpath", "-ldflags=" + link, "-o", "binary path", "./cmd/theora"}},
		{name: "C equal relative", dir: filepath.Dir(root), argv: []string{"go", "-C=" + filepath.Base(root), "vet", "./..."}, want: []string{"go", "-C=" + filepath.Base(root), "vet", "-trimpath", "-ldflags=" + link, "./..."}},
		{name: "C foreign root", dir: root, argv: []string{"go", "-C", other, "build", "./..."}},
		{name: "command C split checkout", dir: second, argv: []string{"go", "build", "-C", root, "-o", "binary path", "./cmd/theora"}, want: []string{"go", "build", "-C", root, "-trimpath", "-ldflags=" + link, "-o", "binary path", "./cmd/theora"}},
		{name: "command C equal relative checkout", dir: root, argv: []string{"go", "test", "-C=second source tree", "-run=Chosen", "-count=1", "./..."}, want: []string{"go", "test", "-C=second source tree", "-trimpath", "-ldflags=" + secondLink, "-run=Chosen", "-count=1", "./..."}},
		{name: "command C into source", dir: other, argv: []string{"go", "run", "-C", root, "./cmd/theora", "-trimpath=false"}, want: []string{"go", "run", "-C", root, "-trimpath", "-ldflags=" + link, "./cmd/theora", "-trimpath=false"}},
		{name: "command C into other module", dir: root, argv: []string{"go", "vet", "-C=" + other, "./..."}},
		{name: "command C list output", dir: other, argv: []string{"go", "list", "-C", root, "-export", "./..."}, want: []string{"go", "list", "-C", root, "-trimpath", "-ldflags=" + link, "-export", "./..."}},
		{name: "command C missing directory", dir: root, argv: []string{"go", "build", "-C"}, fail: true},
		{name: "command C empty directory", dir: root, argv: []string{"go", "build", "-C="}, fail: true},
		{name: "revision and split ldflags", dir: root, argv: []string{"go", "build", "-ldflags", "-s -w -X main.BuildRevision=abc", "./cmd/theora"}, want: []string{"go", "build", "-trimpath", "-ldflags", "-s -w -X main.BuildRevision=abc " + link, "./cmd/theora"}},
		{name: "empty external linker value", dir: root, argv: []string{"go", "build", `-ldflags=-extldflags ''`, "./..."}, want: []string{"go", "build", "-trimpath", `-ldflags=-extldflags "" ` + link, "./..."}},
		{name: "patterned ldflags", dir: root, argv: []string{"go", "build", "-ldflags=all=-s", "./..."}, want: []string{"go", "build", "-trimpath", "-ldflags=" + link, "-ldflags=all=-s " + link, "./..."}},
		{name: "run program args untouched", dir: root, argv: []string{"go", "run", "-tags", "one,two", "./cmd/theora", "-trimpath=false", "-ldflags", ""}, want: []string{"go", "run", "-trimpath", "-ldflags=" + link, "-tags", "one,two", "./cmd/theora", "-trimpath=false", "-ldflags", ""}},
		{name: "test binary args untouched", dir: root, argv: []string{"go", "test", "./...", "-args", "-trimpath=false", "-ldflags", ""}, want: []string{"go", "test", "-trimpath", "-ldflags=" + link, "./...", "-args", "-trimpath=false", "-ldflags", ""}},
		{name: "double dash binary args", dir: root, argv: []string{"go", "test", "./...", "--args", "--trimpath=false"}, want: []string{"go", "test", "-trimpath", "-ldflags=" + link, "./...", "--args", "--trimpath=false"}},
		{name: "already prepared", dir: root, argv: []string{"go", "build", "-trimpath=true", "-ldflags=" + link, "./..."}},
		{name: "double dash linker", dir: root, argv: []string{"go", "build", "--ldflags=-w", "./..."}, want: []string{"go", "build", "-trimpath", "-ldflags=-w " + link, "./..."}},
		{name: "double dash conflict", dir: root, argv: []string{"go", "build", "--trimpath=false", "./..."}, fail: true},
		{name: "trimpath conflict", dir: root, argv: []string{"go", "build", "-trimpath=false", "./..."}, fail: true},
		{name: "root conflict", dir: root, argv: []string{"go", "build", "-ldflags=-X github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=wrong", "./..."}, fail: true},
		{name: "root equal conflict", dir: root, argv: []string{"go", "build", "-ldflags=-X=github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=wrong", "./..."}, fail: true},
		{name: "invalid linker quoting", dir: root, argv: []string{"go", "build", "-ldflags='unfinished", "./..."}, fail: true},
		{name: "missing linker value", dir: root, argv: []string{"go", "build", "-ldflags"}, fail: true},
		{name: "missing C value", dir: root, argv: []string{"go", "-C"}, fail: true},
		{name: "missing command dir", dir: filepath.Join(root, "absent"), argv: []string{"go", "build", "./..."}, fail: true},
		{name: "inherited linker flags", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-race '-ldflags=-s'"}, want: []string{"go", "build", "-trimpath", "-ldflags=-s " + link, "./..."}},
		{name: "inherited patterned flags", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=off", "GOFLAGS='-ldflags=all=-s'"}, want: []string{"go", "build", "-trimpath", "-ldflags=" + link, "-ldflags=all=-s " + link, "./..."}},
		{name: "inherited and explicit order", dir: root, argv: []string{"go", "build", "-ldflags=-w", "./..."}, env: []string{"GOENV=off", "GOFLAGS='-ldflags=-s'"}, want: []string{"go", "build", "-trimpath", "-ldflags=-s " + link, "-ldflags=-w " + link, "./..."}},
		{name: "inherited root conflict", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=off", "GOFLAGS='-ldflags=-X github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=wrong'"}, fail: true},
		{name: "invalid inherited quoting", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=off", "GOFLAGS='unfinished"}, fail: true},
		{name: "unreadable saved settings", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=" + root}, fail: true},
		{name: "explicit trimpath overrides default", dir: root, argv: []string{"go", "build", "-trimpath=true", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-trimpath=false"}, want: []string{"go", "build", "-ldflags=" + link, "-trimpath=true", "./..."}},
		{name: "inherited trimpath conflict", dir: root, argv: []string{"go", "test", "./..."}, env: []string{"GOENV=off", "GOFLAGS=-trimpath=false"}, fail: true},
		{name: "saved flags", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=" + settings}, want: []string{"go", "build", "-trimpath", "-ldflags=-w " + link, "./..."}},
		{name: "environment overrides saved flags", dir: root, argv: []string{"go", "build", "./..."}, env: []string{"GOENV=" + settings, "GOFLAGS=-tags=custom"}, want: []string{"go", "build", "-trimpath", "-ldflags=" + link, "./..."}},
	}
	for _, command := range [][]string{{"build"}, {"test"}, {"run"}, {"vet"}, {"list", "-export"}, {"list", "-compiled"}} {
		argv := append([]string{"go"}, command...)
		argv = append(argv, "./...")
		want := []string{"go", command[0], "-trimpath", "-ldflags=" + link}
		want = append(want, command[1:]...)
		want = append(want, "./...")
		rows = append(rows, goBuildRow{name: strings.Join(command, " "), dir: root, argv: argv, want: want})
	}
	return rows
}
