package conversation

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestReadShell(t *testing.T) {
	for _, tc := range []struct {
		shell, command string
		paths          []string
	}{
		{"sh", "cat file.txt", []string{"project/file.txt"}},
		{"sh", `cat '두 글자.txt' "two words.txt" bare\ path.txt`, []string{"project/두 글자.txt", "project/two words.txt", "project/bare path.txt"}},
		{"sh", "cd sub && cat one; cat\ttwo", []string{"project/sub/one", "project/sub/two"}},
		{"sh", "cat file\\ ", []string{"project/file "}},
		{"sh", "cat file;  ", []string{"project/file"}},
		{"sh", "cat missing && cd skipped && cat skipped; cat last", []string{"project/missing", "project/last"}},
		{"cmd.exe", `CD /D "two words" && TYPE one & type "두 글자"`, []string{"project/two words/one", "project/two words/두 글자"}},
		{"cmd.exe", "type NUL", []string{"project/NUL"}},
		{"sh", `cat "bad|path"`, nil},
		{"sh", "cat file > out", nil},
		{"sh", "cat file | cat other", nil},
		{"sh", "cat $FILE", nil},
		{"cmd.exe", "type %FILE%", nil},
		{"cmd.exe", "type *.txt", nil},
		{"sh", "(cat file)", nil},
		{"sh", "cat file\ncat other", nil},
		{"sh", "cat file\\\nother", nil},
		{"sh", "cat one && echo two", nil},
		{"sh", "cat one & cat two", nil},
		{"cmd.exe", "type one; type two", nil},
		{"sh", "cat -n file", nil},
		{"sh", "head -n 2 file", nil},
		{"cmd.exe", "type /p file", nil},
		{"cmd.exe", "cd /x dir & type file", nil},
		{"cmd.exe", "type 'one two'", nil},
		{"sh", "cat 'unclosed", nil},
		{"cmd.exe", `type "unclosed`, nil},
		{"sh", "cat one &&", nil},
		{"cmd.exe", "type", nil},
	} {
		t.Run(tc.shell+" "+tc.command, func(t *testing.T) {
			var paths []string
			out, err := readShell(tc.command, tc.shell, "project", func(path string) (string, bool, error) {
				paths = append(paths, filepath.ToSlash(path))
				return "", filepath.Base(path) == "missing", nil
			})
			if err != nil || (out == "") != (tc.paths == nil) || !slices.Equal(paths, tc.paths) {
				t.Fatalf("readShell = %q, %v, %v; want paths %v", out, paths, err, tc.paths)
			}
		})
	}
}
