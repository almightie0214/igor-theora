package release

import (
	"context"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type Host interface {
	CanStart() bool
	Sync(context.Context, string, string, string) (string, error)
	DeleteBranch(context.Context, string, string, string) error
	Gate(context.Context, *Run) (gate.Report, string, error)
	// Review must pass Run.PriorFindings to the agent with the supplied packet.
	Review(context.Context, *Run, string) (agent.Review, store.Usage, error)
	Finish(context.Context, *Run, error) error
	RemoveTree(context.Context, string) error
	PushState(bool)
}

type Git interface {
	Head(context.Context) (string, error)
	FileAt(context.Context, string, string) ([]byte, error)
	GoalDesignBase(context.Context, string, string, string) (string, bool, error)
	BranchHead(context.Context, string) (string, bool, error)
	Upstream(context.Context, string) (string, bool, error)
	Push(context.Context, string, string) error
	PushCommit(context.Context, string, string, string) error
	Fetch(context.Context, string, string) (gitops.CommandResult, error)
	MergeBase(context.Context, string, string) (string, gitops.CommandResult, error)
	RevList(context.Context, string, string) ([]string, gitops.CommandResult, error)
	IsAncestor(context.Context, string, string) (bool, error)
	AddWorktree(context.Context, string, string, string) error
	DiffStat(context.Context, string, string) ([]byte, error)
	AdvanceBranch(context.Context, string, string, string) (gitops.CommandResult, error)
}

type Hosting interface {
	CreateIssue(context.Context, string, string) (int, string, []gitops.CommandResult, error)
	PRState(context.Context, int) (string, []gitops.CommandResult, error)
	OpenPR(context.Context, string, string) (int, string, bool, bool, []gitops.CommandResult, error)
	CreatePR(context.Context, string, string, string, string) (int, string, []gitops.CommandResult, error)
	CommentPR(context.Context, int, string) ([]gitops.CommandResult, error)
	PRHead(context.Context, int) (string, []gitops.CommandResult, error)
	ReadyPR(context.Context, int) ([]gitops.CommandResult, error)
	MergePR(context.Context, int, string) (string, []gitops.CommandResult, error)
}

var _ Hosting = gitops.GitHub{}

type Clock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
}
