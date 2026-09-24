//go:build theora_fixture && windows

package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func sessionStartCommand(t *testing.T, server *LocalAPIServer, target flow.ExecutionTarget, id string) flow.StartExecutionCommand {
	t.Helper()
	return runtimeStartCommand(t, server.runtime, server.handler, target, id)
}

func runtimeStartCommand(t *testing.T, runtime *bridgeRuntime, api *LocalAPI, target flow.ExecutionTarget, id string) flow.StartExecutionCommand {
	t.Helper()
	preview, err := runtime.root.flow.PreviewExecutionStart(t.Context(), api.flowCaller(), flow.ExecutionStartPreviewRequest{Target: target, Mode: flow.StartExact})
	if err != nil {
		t.Fatal(err)
	}
	return flow.StartExecutionCommand{
		Target: target, CommandID: id, Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration,
		ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "fixture explicit start",
	}
}

func startSessionExecution(t *testing.T, server *LocalAPIServer, command flow.StartExecutionCommand) flow.ExecutionStartReceipt {
	t.Helper()
	return startRuntimeExecution(t, server.runtime, server.development, server.handler, command)
}

func startRuntimeExecution(t *testing.T, runtime *bridgeRuntime, session *developmentSession, api *LocalAPI, command flow.StartExecutionCommand) flow.ExecutionStartReceipt {
	t.Helper()
	receipt, err := session.startExecution(t.Context(), api.flowCaller(), command)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}
