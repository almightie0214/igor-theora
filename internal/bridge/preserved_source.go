package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

var ErrPreservedSourceProtected = errors.New("original source connection remains protected")

type PreservedSourceActivationCommand struct {
	Source, Command, Path string
	Project               flow.ProjectKey
	Workflow              string
	SourceWorkflow        string
	AccountingIdentity    string
	WorkspaceExecution    string
	AccountingContext     string
	Task                  flow.TaskID
}

type PreservedSourceActivationReceipt struct {
	Protection flow.PreservedSourceProtectionReceipt
	Seal       studio.PreservedSourceSeal
	Accounting studio.PreservedSourceAccountingReceipt
	Connection *flow.PreservedSourceConnectionReceipt
}

func preservedSourceStudioBinding(binding *flow.PreservedSourceBinding) *studio.PreservedSourceBinding {
	if binding == nil {
		return nil
	}
	return &studio.PreservedSourceBinding{Source: binding.Source, SourceWorkflow: binding.SourceWorkflow, AccountingIdentity: binding.AccountingIdentity, WorkspaceExecution: binding.WorkspaceExecution, AccountingContext: binding.AccountingContext, SealDigest: binding.SealDigest, AccountingDigest: binding.AccountingDigest, ConnectionDigest: binding.ConnectionDigest}
}

// ActivatePreservedSource is explicit owner orchestration, never startup or
// query recovery. It grants no Start, current claim or Session authority.
func (r Root) ActivatePreservedSource(ctx context.Context, c PreservedSourceActivationCommand) (out PreservedSourceActivationReceipt, err error) {
	if r.studio == nil {
		return out, studio.ErrUnavailable
	}
	request, _ := json.Marshal(c)
	activationDigest := sha256.Sum256(request)
	replayed, found, err := r.replayPreservedSourceActivation(ctx, c, activationDigest)
	if err != nil || found {
		return replayed, err
	}
	if err = r.flow.BeginPreservedSourceConnection(ctx, flow.PreservedSourceIntentCommand{Source: c.Source, Command: c.Command, Project: c.Project, Workflow: c.Workflow, Task: c.Task, AccountingContext: c.AccountingContext, ActivationDigest: activationDigest}); err != nil {
		return out, err
	}
	lease, guard, err := preservedSourceLease(c.Path)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, lease.Close()) }()
	files, digest, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil {
		return out, err
	}
	protection := flow.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/protect", Path: c.Path, Digest: digest}
	for _, file := range files {
		protection.Files = append(protection.Files, flow.PreservedSourceFile{Path: file.Path, Size: file.Size, Digest: file.Digest, Missing: file.Missing})
	}
	out.Protection, err = r.flow.ProtectPreservedSource(ctx, protection, guard)
	if err != nil {
		return out, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, r.flow.PreservedSourceConnectionFailed(context.WithoutCancel(ctx), c.Source, err.Error()))
		}
	}()
	out.Seal, err = r.studio.SealPreservedSource(ctx, studio.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/seal", Path: c.Path, Digest: digest}, guard)
	if err != nil {
		return out, err
	}
	sourceWorkflow, err := selectPreservedSourceWorkflow(c, out.Protection)
	if err != nil {
		return out, err
	}
	accountIdentity, err := selectPreservedSourceAccount(c, out.Seal, sourceWorkflow)
	if err != nil {
		return out, err
	}
	workspaceExecution, err := selectPreservedSourceWorkspace(c, out.Seal, sourceWorkflow)
	if err != nil {
		return out, err
	}
	accounting := studio.PreservedSourceAccountingCommand{Source: c.Source, Command: c.Command + "/accounting", Project: string(c.Project), Workflow: c.Workflow, SourceWorkflow: sourceWorkflow, SealDigest: digest}
	out.Accounting, err = r.studio.LinkPreservedSourceAccounting(ctx, accounting, func(ctx context.Context, project, workflow string) error {
		return r.flow.ValidatePreservedSourceTarget(ctx, flow.ProjectKey(project), workflow, c.Task)
	})
	if err != nil {
		return out, err
	}
	connection := flow.PreservedSourceConnectionCommand{Source: c.Source, Command: c.Command + "/connect", Project: c.Project, Workflow: c.Workflow, SourceWorkflow: sourceWorkflow, AccountingIdentity: accountIdentity, WorkspaceExecution: workspaceExecution, AccountingContext: c.AccountingContext, ActivationDigest: activationDigest, Task: c.Task, SealDigest: digest, AccountingDigest: out.Accounting.Digest}
	connected, err := r.flow.ConnectPreservedSource(ctx, connection, func(ctx context.Context, q flow.PreservedSourceConnectionCommand) error {
		if e := guard(ctx, c.Path); e != nil {
			return e
		}
		if !out.Seal.WriterEnded || !out.Seal.WorkspacePreserved {
			return fmt.Errorf("%w: %s", ErrPreservedSourceProtected, strings.Join(out.Seal.Limitations, "; "))
		}
		if q.Source != out.Seal.Source || q.SealDigest != out.Seal.Digest || q.AccountingDigest != out.Accounting.Digest || string(q.Project) != out.Accounting.Project || q.Workflow != out.Accounting.Workflow {
			return studio.ErrConflict
		}
		return nil
	})
	if err == nil {
		out.Connection = &connected
	}
	return out, err
}

func selectPreservedSourceWorkspace(c PreservedSourceActivationCommand, seal studio.PreservedSourceSeal, workflow string) (string, error) {
	var matched []string
	for _, workspace := range seal.Workspaces {
		if workspace.Preservation.Workflow == workflow && (c.WorkspaceExecution == "" || workspace.Execution == c.WorkspaceExecution) {
			matched = append(matched, workspace.Execution)
		}
	}
	if len(matched) == 1 {
		return matched[0], nil
	}
	if len(matched) == 0 && len(seal.Workspaces) == 0 {
		return "", nil
	}
	return "", fmt.Errorf("%w: select exact original preserved workspace execution", ErrPreservedSourceProtected)
}

func selectPreservedSourceAccount(c PreservedSourceActivationCommand, seal studio.PreservedSourceSeal, sourceWorkflow string) (string, error) {
	var matched []string
	for _, account := range seal.Accounts {
		if account.Project == string(c.Project) && account.Workflow == sourceWorkflow && (c.AccountingIdentity == "" || c.AccountingIdentity == account.Identity) {
			matched = append(matched, account.Identity)
		}
	}
	if len(matched) == 1 {
		return matched[0], nil
	}
	if len(matched) == 0 && c.AccountingIdentity == "" {
		return "unavailable/" + seal.Source + "/" + sourceWorkflow, nil
	}
	return "", fmt.Errorf("%w: select an authenticated original cumulative account", ErrPreservedSourceProtected)
}

func selectPreservedSourceWorkflow(c PreservedSourceActivationCommand, p flow.PreservedSourceProtectionReceipt) (string, error) {
	var matching []string
	for _, source := range p.Workflows {
		if source.Project == c.Project && (c.SourceWorkflow == "" || source.Workflow == c.SourceWorkflow) {
			matching = append(matching, source.Workflow)
		}
	}
	if len(matching) != 1 {
		return "", fmt.Errorf("%w: specify an authenticated original Workflow", ErrPreservedSourceProtected)
	}
	return matching[0], nil
}

// Acquiring the original existing lock proves its Bridge writer has ended. The
// metadata bytes are untouched; descendant proof comes from native Studio receipts.
func preservedSourceLease(path string) (*runtimeLease, func(context.Context, string) error, error) {
	if !filepath.IsAbs(path) {
		return nil, nil, ErrPreservedSourceProtected
	}
	lockPath := filepath.Join(filepath.Dir(path), "bridge.lock")
	file, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	if err = tryLockFile(file); err != nil {
		return nil, nil, errors.Join(ErrPreservedSourceProtected, err, file.Close())
	}
	lease := &runtimeLease{file: file}
	guard := func(ctx context.Context, wanted string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if wanted != path {
			return ErrPreservedSourceProtected
		}
		open, err := file.Stat()
		if err != nil {
			return err
		}
		current, err := os.Stat(lockPath)
		if err != nil {
			return err
		}
		if !os.SameFile(open, current) {
			return ErrPreservedSourceProtected
		}
		return nil
	}
	return lease, guard, nil
}
func (r Root) replayPreservedSourceActivation(ctx context.Context, c PreservedSourceActivationCommand, digest [32]byte) (out PreservedSourceActivationReceipt, found bool, err error) {
	prior, err := r.flow.QueryPreservedSource(ctx, c.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if prior.Connection == nil || prior.Connection.Command != c.Command+"/connect" {
		return out, false, nil
	}
	if prior.Connection.ActivationDigest != digest {
		return out, false, studio.ErrConflict
	}
	out.Protection, out.Connection = prior.Protection, prior.Connection
	out.Seal, err = r.studio.QueryPreservedSource(ctx, c.Source)
	if err != nil {
		return out, true, err
	}
	out.Accounting, err = r.studio.QueryPreservedSourceAccountingLink(ctx, c.Source, c.Command+"/accounting")
	return out, true, err
}
