package session_test

import (
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"slices"
	"strings"
	"testing"
)

func TestTranscriptPreservedShellOutput(t *testing.T) {
	tail := []string{"3", "4", "5", "6", "7", "8", "9", "10"}
	const path = `C:\run\shell-output\stdout-1.log`
	output := "head\n[... truncated: 10500 bytes; full output in " + path + " ...]\n1\n2\n" + strings.Join(tail, "\n") + "\n"
	w := &worker{shellResult: sandbox.Result{Stdout: []byte(output), Exit: 7}}
	p := &provider{replies: []codex.Response{reply(call("s", "shell", `{"command":"test"}`)), reply(report("done"))}}
	spec := implementerSession(t, p, w)
	if _, err := session.Run(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	v, err := session.ReadTranscript(t.Context(), spec.Transcript)
	if err != nil {
		t.Fatal(err)
	}
	c := v.Commands[0]
	if !slices.Equal(c.Tail, tail) || *c.Exit != 7 || c.OutputBytes != 10500 || !c.Truncated {
		t.Fatal(c)
	}
	if len(c.Files) != 1 || c.Files[0].Path != path || c.Files[0].Bytes != 10500 {
		t.Fatal(c.Files)
	}
}
