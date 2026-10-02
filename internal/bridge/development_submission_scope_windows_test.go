//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func scopeCorrection(t *testing.T, raw []byte) []studio.SubmissionIssue {
	t.Helper()
	var request struct {
		Input []struct{ Content []struct{ Text string } }
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatal(err)
	}
	for i := len(request.Input) - 1; i >= 0; i-- {
		item := request.Input[i]
		for _, content := range item.Content {
			_, issues, ok := strings.Cut(content.Text, "Issues: ")
			if !ok {
				continue
			}
			if strings.Contains(content.Text, "SENSITIVE_IGNORED_NAME") || strings.Contains(content.Text, "PRIVATE_IGNORED_BYTES") {
				t.Fatal("ignored material appeared in model correction")
			}
			var out []studio.SubmissionIssue
			if err := json.Unmarshal([]byte(issues), &out); err != nil {
				t.Fatal(err)
			}
			return out
		}
	}
	t.Fatal("model did not receive durable submission correction")
	return nil
}

func TestDevelopmentSubmissionScopeCorrectsBeforeSeal(t *testing.T) {
	rt, b, wire, _, _ := developmentRuntime(t, nil, nil, 0)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "scope-correction", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if sessionFixtureOutputContract(raw) == "findings_and_verdict" {
			fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed exact candidate","verdict":"pass","findings":[]}`, "", ""))
			return
		}
		calls++
		output := studio.LoopOutput{Contract: "implementation_result", Summary: "source written"}
		switch calls {
		case 1:
			workspace := readDevelopmentWorkspace(t, b.Development.WorktreeRoot)
			if err := os.WriteFile(filepath.Join(workspace.Path, ".gitignore"), []byte("private/\n"), 0600); err != nil {
				t.Error(err)
				return
			}
			if err := os.Mkdir(filepath.Join(workspace.Path, "private"), 0700); err != nil {
				t.Error(err)
				return
			}
			if err := os.WriteFile(filepath.Join(workspace.Path, "private", "SENSITIVE_IGNORED_NAME"), []byte("PRIVATE_IGNORED_BYTES"), 0600); err != nil {
				t.Error(err)
				return
			}
			fmt.Fprint(w, developmentStream("", "workspace_write", `{"path":"required.go","content":"package required\n"}`))
			return
		case 2: // Missing current scope shape must be corrected, never sealed.
		case 3:
			if issues := scopeCorrection(t, raw); issues[0].Path != "$.submitted_paths" {
				t.Error(issues)
			}
			output.SubmittedPaths = []string{"required.go"}
		case 4:
			if issues := scopeCorrection(t, raw); !strings.Contains(issues[0].Reason, "omitted") {
				t.Error(issues)
			}
			output.SubmittedPaths = []string{".gitignore", "required.go"}
		case 5:
			issues := scopeCorrection(t, raw)
			if issues[0].Path != "$.excluded_inventory" {
				t.Error(issues)
			}
			var ack studio.ExcludedInventory
			if err := json.Unmarshal([]byte(issues[0].Expected), &ack); err != nil {
				t.Error(err)
			}
			output.SubmittedPaths = []string{".gitignore", "required.go"}
			output.ExcludedInventory = &ack
		default:
			t.Error("unexpected model repeat", calls)
			http.Error(w, "unexpected repeat", 500)
			return
		}
		body, _ := json.Marshal(output)
		fmt.Fprint(w, developmentStream(string(body), "", ""))
	}))
	t.Cleanup(server.Close)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{wire, server.Client(), server.URL}})
	rt.agents.codex = studio.NewCodexExecutor(rt.agents.store)
	result, err := executeDevelopmentResult(t.Context(), rt, q, b)
	if err != nil || len(result.Artifacts) != 1 || calls != 5 {
		t.Fatal(result, err, calls)
	}
	var count int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='submission_processing'`).Scan(&count); err != nil || count != 3 {
		t.Fatal("corrections were not durable", count, err)
	}
	submission, _, _, found, err := rt.agents.store.ReadImplementationSubmissionResult(t.Context(), q.RunID)
	if err != nil || !found || submission.SubmittedPathCount != 2 || submission.ExcludedInventory.Count != 1 {
		t.Fatal(submission, found, err)
	}
	workspace := readDevelopmentWorkspace(t, b.Development.WorktreeRoot)
	if got, err := os.ReadFile(filepath.Join(workspace.Path, "private", "SENSITIVE_IGNORED_NAME")); err != nil || string(got) != "PRIVATE_IGNORED_BYTES" {
		t.Fatal("ignored material changed", err)
	}
	operation, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "seal-submission")
	if err != nil || operation.Operation.State != "settled" {
		t.Fatal("correctable scopes parked seal effect", operation.Operation, err)
	}
	assertSubmissionScopeExactReview(t, rt, b, workspace, submission)
}

func assertSubmissionScopeExactReview(t *testing.T, rt *bridgeRuntime, binding AgentBinding, original studio.WorktreeReceipt, submission studio.ImplementationSubmission) {
	t.Helper()
	candidate := reviewDevelopmentFixture(t, rt, binding, "scope")
	if candidate.Tree != submission.ProspectiveTree {
		t.Fatal("gate/review candidate differs from the sealed submission", candidate.Tree, submission.ProspectiveTree)
	}
	paths := developmentGit(t, binding.Development.GitRepository, "ls-tree", "-r", "--name-only", candidate.Commit)
	for _, required := range []string{".gitignore", "required.go"} {
		if !strings.Contains("\n"+paths+"\n", "\n"+required+"\n") {
			t.Fatal("exact candidate omitted required source", required)
		}
	}
	if strings.Contains(paths, "SENSITIVE_IGNORED_NAME") {
		t.Fatal("excluded material reached the exact candidate")
	}
	if got, err := os.ReadFile(filepath.Join(original.Path, "private", "SENSITIVE_IGNORED_NAME")); err != nil || string(got) != "PRIVATE_IGNORED_BYTES" {
		t.Fatal("finalize/capture/prepare/gate/review changed original excluded material", err)
	}
	t.Log("normal submission corrections -> finalize/capture -> prepare -> exact Gate/Review; original excluded bytes preserved")
}
