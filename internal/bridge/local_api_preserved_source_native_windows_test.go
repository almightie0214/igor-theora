//go:build windows

package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIPreservedSourceNativeReceiptsStayCompactAndEffectFree(t *testing.T) {
	rt, c, activated := activatedNativeSourceFixture(t)
	if len(activated.Seal.Accounts) == 0 || !slices.ContainsFunc(activated.Seal.Evidence, func(e studio.PreservedSourceEvidence) bool { return len(e.Raw) > 0 }) {
		t.Fatal("native fixture lacks private original account/evidence payload")
	}
	files, before, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	api, token, err := rt.newLocalAPI(LocalAPIConfig{Project: c.Project, Principal: "operator", AuthorityRevision: "native-source-test", PreservedSources: map[string]string{c.Source: c.Path}}, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	status, err := rt.root.flow.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || len(status.HeldResources) != 1 || !slices.Contains(status.HeldResources[0].EffectKeys, "native-original-effect") {
		t.Fatal("native physical effect reservation missing", status, err)
	}
	status.Protection.Workflows = slices.DeleteFunc(status.Protection.Workflows, func(w flow.PreservedSourceWorkflow) bool { return w.Project != c.Project })
	assertNativeSourceAPILockedReplay(t, api, token, c, activated, status)
	assertNativeSourceAPIReconciliation(t, api, token, c, status)
	assertNativeSourceAPIUnchanged(t, rt, c, files, before)
}

func assertNativeSourceAPIUnchanged(t *testing.T, rt *bridgeRuntime, c PreservedSourceActivationCommand, files []studio.PreservedSourceFile, before [32]byte) {
	t.Helper()
	afterFiles, after, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil || before != after || !reflect.DeepEqual(files, afterFiles) {
		t.Fatal("LocalAPI changed original DB/WAL/SHM identity", err)
	}
	scope, err := rt.root.flow.QueryExecutionScope(t.Context(), c.Project)
	if err != nil || scope.Active {
		t.Fatal("source API granted Start", scope, err)
	}
	for _, table := range []string{"flow_executions", "studio_runs", "studio_sessions"} {
		var count int
		if err = rt.database.QueryRow(`SELECT count(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatal("source API fabricated current lifecycle", table, count, err)
		}
	}
}

func assertNativeSourceAPILockedReplay(t *testing.T, api *LocalAPI, token string, c PreservedSourceActivationCommand, activated PreservedSourceActivationReceipt, status flow.PreservedSourceStatus) {
	t.Helper()
	lease, _, err := preservedSourceLease(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	second, _, err := preservedSourceLease(c.Path)
	if second != nil {
		_ = second.Close()
	}
	if !errors.Is(err, ErrPreservedSourceProtected) {
		t.Fatal("original native writer lock remained available", err)
	}
	command := localPreservedSourceCommand{Project: c.Project, Source: c.Source, Command: c.Command, Workflow: c.Workflow, SourceWorkflow: c.SourceWorkflow, AccountingIdentity: c.AccountingIdentity, AccountingContext: c.AccountingContext, WorkspaceExecution: c.WorkspaceExecution, Task: c.Task}
	receipt := localResult[json.RawMessage](t, api, token, "/api/storage/source/activate", command)
	assertNativeSourcePublicJSON(t, receipt, localPreservedSourceReceipt{Source: c.Source, Command: c.Command, SourceDigest: activated.Seal.Digest, AccountingDigest: activated.Accounting.Digest, Connection: activated.Connection})
	query := localPreservedSourceQuery{Project: c.Project, Source: c.Source}
	projection := localResult[json.RawMessage](t, api, token, "/api/storage/source/query", query)
	assertNativeSourcePublicJSON(t, projection, status)
}

func assertNativeSourceAPIReconciliation(t *testing.T, api *LocalAPI, token string, c PreservedSourceActivationCommand, status flow.PreservedSourceStatus) {
	t.Helper()
	command := localPreservedSourceReconciliation{Project: c.Project, Source: c.Source, Command: "observe-native-api"}
	raw := localResult[json.RawMessage](t, api, token, "/api/storage/source/reconcile", command)
	var first localPreservedSourceReceipt
	if err := json.Unmarshal(raw, &first); err != nil {
		t.Fatal(err)
	}
	assertNativeSourcePublicJSON(t, raw, first)
	if first.Source != c.Source || first.Command != command.Command || first.SourceDigest != status.Protection.Digest || first.Effects == nil || len(first.Effects.Released) != 0 || first.Effects.ReceiptDigest == ([32]byte{}) {
		t.Fatal("reconciliation lost immutable receipt or released unknown native effect", first)
	}
	lease, _, err := preservedSourceLease(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	replay := localResult[json.RawMessage](t, api, token, "/api/storage/source/reconcile", command)
	assertNativeSourcePublicJSON(t, replay, first)
	query := localResult[json.RawMessage](t, api, token, "/api/storage/source/query", localPreservedSourceQuery{Project: c.Project, Source: c.Source})
	assertNativeSourcePublicJSON(t, query, status)
}

// Exact public JSON also rejects extra original manifests, accounts, process
// evidence and raw Studio seals that decoding only into a DTO would ignore.
func assertNativeSourcePublicJSON(t *testing.T, got json.RawMessage, want any) {
	t.Helper()
	expected, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), expected) {
		t.Fatalf("source API leaked or changed its public projection:\n%s\nwant:\n%s", got, expected)
	}
}
