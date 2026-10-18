package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestGateTestExecution(t *testing.T) {
	for _, tc := range []struct {
		name, listing string
		args          []string
		fail          string
		want          [][]string
		bad           bool
	}{
		{name: "both", listing: "a\n" + commandPackage + "\na\nb\n", args: []string{"--all"}, want: [][]string{{"list", "--", "./..."}, {"test", "a", "b", "-count=1", "-timeout=2m0s"}, {"test", commandPackage, "-count=1", "-timeout=2m0s"}}},
		{name: "command only", listing: commandPackage, args: []string{"./cmd/theora"}, want: [][]string{{"list", "--", "./cmd/theora"}, {"test", commandPackage, "-count=1", "-timeout=2m0s"}}},
		{name: "rest only", listing: "a", args: []string{"./a"}, want: [][]string{{"list", "--", "./a"}, {"test", "a", "-count=1", "-timeout=2m0s"}}},
		{name: "list failure", listing: "partial", args: []string{"./..."}, fail: "list", bad: true, want: [][]string{{"list", "--", "./..."}}},
		{name: "canceled child", listing: "a\n" + commandPackage, args: []string{"./..."}, fail: "cancel", bad: true, want: [][]string{{"list", "--", "./..."}, {"test", "a", "-count=1", "-timeout=2m0s"}}},
		{name: "empty expansion", args: []string{"./none/..."}, bad: true, want: [][]string{{"list", "--", "./none/..."}}},
		{name: "stop on test failure", listing: "a\n" + commandPackage, args: []string{"./..."}, fail: "test", bad: true, want: [][]string{{"list", "--", "./..."}, {"test", "a", "-count=1", "-timeout=2m0s"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			var calls [][]string
			command := func(args []string, out, diag io.Writer) error {
				calls = append(calls, append([]string(nil), args...))
				if args[0] == "list" {
					fmt.Fprint(out, tc.listing)
				} else {
					fmt.Fprint(out, "test stdout\n")
					fmt.Fprint(diag, "test stderr\n")
				}
				if tc.fail == "cancel" && args[0] == "test" {
					return context.Canceled
				}
				if args[0] == tc.fail {
					return errors.New("command failed")
				}
				return nil
			}
			code := execute(append([]string{"-timeout=2m"}, tc.args...), &stdout, &stderr, command)
			if (code != 0) != tc.bad || !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("exit=%d calls=%q want=%q stderr=%s", code, calls, tc.want, &stderr)
			}
			tests := len(calls) - 1
			if strings.Count(stdout.String(), " start argv=") != tests || strings.Count(stdout.String(), " end exit=") != tests {
				t.Fatalf("missing boundaries: %s", &stdout)
			}
			if tests > 0 && (!strings.Contains(stdout.String(), "test stdout") || !strings.Contains(stderr.String(), "test stderr")) {
				t.Fatal("lost child streams")
			}
			message := "command failed"
			if tc.fail == "cancel" {
				message = "context canceled"
			}
			if tc.fail != "" && !strings.Contains(stderr.String(), message) {
				t.Fatal("lost failure", &stderr)
			}
		})
	}
	for _, args := range [][]string{nil, {"-timeout=2m"}, {"./a"}, {"-timeout=0", "./a"}, {"-timeout=-1s", "./a"}, {"-timeout=bad", "./a"}, {"-timeout=2m", ""}, {"-timeout=2m", "./a", "-run=none"}} {
		var output bytes.Buffer
		code := execute(args, &output, &output, func([]string, io.Writer, io.Writer) error { t.Fatal("invalid args executed Go"); return nil })
		if code == 0 || output.Len() == 0 {
			t.Fatalf("args=%q exit=%d output=%s", args, code, &output)
		}
	}
}
