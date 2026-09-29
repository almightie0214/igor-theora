//go:build windows && amd64

package studio

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestProcessNodeCryptoInitialization(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("WorkUnit executable is not installed")
	}
	t.Setenv("STUDIO_SECRET_CANARY", "must-not-inherit")
	t.Setenv("SystemRoot", "not-the-system-directory")
	s, request := processFixture(t)
	request.Executable = node
	request.Args = []string{"-e", `const crypto=require('node:crypto'); if(process.env.STUDIO_SECRET_CANARY)process.exit(9); crypto.randomBytes(16); console.log('node-crypto-ready');`}
	result, err := s.spawnProcess(context.Background(), request, func(context.Context, ProcessApproval) error { return nil })
	if err != nil || result.Status != ToolSucceeded || result.ExitCode != 0 || strings.TrimSpace(string(result.Stdout)) != "node-crypto-ready" {
		t.Fatalf("WorkUnit initialization: status=%s exit=%d error=%v stderr=%s", result.Status, result.ExitCode, err, result.Stderr)
	}
}
