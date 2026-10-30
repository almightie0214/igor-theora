package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type Git interface {
	Bind(context.Context, string) (Git, error)
	AbortMerge(context.Context, string) error
	BranchExists(context.Context, string) (bool, error)
	Carry(context.Context, string, string, string, int) (string, error)
	CommitParents(context.Context, string) ([]string, error)
	ConflictFiles(context.Context, string) ([]string, error)
	Confirmed(context.Context, string, string) bool
	DeleteTaskBranch(context.Context, string) error
	Dirty(context.Context, string) (bool, error)
	DropStagedFile(context.Context, string, string) error
	FastForwardTask(context.Context, string, string, string) error
	Local(context.Context, string, ...string) (string, error)
	MergeHead(context.Context, string, string) ([]string, error)
	MoveWorktree(context.Context, string, string) error
	PendingMerge(context.Context, string) bool
	Registration(context.Context, string) (string, string, error)
	RegisteredBranch(context.Context, string) (string, bool, error)
	RemoveOwner(string) error
	RemoveRegistered(context.Context, string) error
	RenameBranch(context.Context, string, string) error
	StageFiles(context.Context, string) ([]string, error)
	TaskState(context.Context, string, string) (gitops.TaskState, error)
	TaskCommitTree(context.Context, string) (string, error)
	TaskMoveState(context.Context, string, string) (gitops.TaskState, error)
	StagedData(context.Context, string, string) ([]byte, error)
	UpstreamLog(context.Context, string, string) ([]string, error)
	WorktreeHead(context.Context, string) (string, error)
	WriteOwner(string, string) error
	Head(context.Context) (string, error)
	IntegrationHead(context.Context) (string, error)
	BranchHead(context.Context, string) (string, bool, error)
	CommitExists(context.Context, string) (bool, error)
	CompareRef(context.Context, string, string, string) (string, error)
	BuildChanged(context.Context, string, string) (bool, error)
	IsAncestor(context.Context, string, string) (bool, error)
	CommitsBetween(context.Context, string, string) ([]string, error)
	Upstream(context.Context, string) (string, bool, error)
	PushCommit(context.Context, string, string, string) error
	Fetch(context.Context, string, string) (gitops.CommandResult, error)
	RemoteHead(context.Context, string, string) (string, error)
	PrepareGoalDesign(context.Context, string) (string, error)
	CommitGoalDesign(context.Context, string, string, string) (string, error)
	CommitBudget(context.Context, string, []byte, string) (string, error)
	RevertCommit(context.Context, string, string, string) (string, error)
	BaseCheckCommit(context.Context, string, string, []string) (string, error)
	LatestDesignHash(context.Context, string, string) (string, error)
	WikiAt(context.Context, string) (map[string]gitops.WikiFile, error)
	WikiWorktree(context.Context, string) (map[string]gitops.WikiFile, error)
	WikiHistory(context.Context, string) (map[string]bool, string, error)
	CommitWiki(context.Context, string, string, int64, []string) (string, error)
	ReleaseWiki(context.Context, int64) error
	CherryPickWiki(context.Context, string, string) (string, error)
	AddWorktree(context.Context, string, string, string) error
	CheckoutDetached(context.Context, string, string) error
	RemoveWorktree(context.Context, string, string) error
	PrepareIntegration(context.Context) (string, error)
	Capture(context.Context, string, gitops.Message) (string, error)
	SubmitTree(context.Context, string, string) (string, []string, error)
	Salvage(context.Context, string, string, string) (int, error)
	Merge(context.Context, string, string, string) (string, error)
	AdvanceBranch(context.Context, string, string, string) (gitops.CommandResult, error)
	BaseTreeFiles(context.Context, string) ([]string, error)
	FileAt(context.Context, string, string) ([]byte, error)
	ChangedFiles(context.Context, string, string) ([]string, error)
	DiffStat(context.Context, string, string) ([]byte, error)
}
