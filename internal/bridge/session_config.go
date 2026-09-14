package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// DevelopmentSessionConfig is trusted local composition. Task/stage bindings
// apply only to matching Flow development contracts, including owner-created
// rounds. Unconfigured Nodes fail closed; HTTP/model input cannot add bindings.
type DevelopmentSessionConfig struct {
	API        LocalAPIConfig
	Capacity   int
	Tasks      []DevelopmentTaskConfig
	CallRoutes []SessionCallRoute
}

type SessionCallRoute struct {
	Route  flow.CallRoute
	Limits flow.CallLimits
}

type DevelopmentTaskConfig struct {
	Goal           flow.GoalID
	Task           flow.TaskID
	Stages         map[flow.DevelopmentStage]AgentBinding
	Nodes          map[flow.NodeID]AgentBinding
	GoExecutable   string
	InputNode      flow.NodeID
	InputExecutor  string
	Specification  string
	TriageExecutor string
}

func readSessionConfig(path string) (DevelopmentSessionConfig, error) {
	var c DevelopmentSessionConfig
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 4<<20 {
		return c, errors.New("session configuration exceeds 4 MiB or is unavailable")
	}
	d := json.NewDecoder(io.LimitReader(f, 4<<20))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		return c, errors.New("invalid development session configuration")
	}
	if d.Decode(new(any)) != io.EOF {
		return c, errors.New("trailing session configuration")
	}
	return c, validateSessionConfig(c)
}

func validateSessionConfig(c DevelopmentSessionConfig) error {
	if c.Capacity < 1 || !localOwnerIdentity(string(c.API.Project)) {
		return errors.New("explicit positive capacity and Project required")
	}
	if c.API.Development != nil {
		if len(c.Tasks) != 0 {
			return errors.New("select project execution or explicit Task bindings")
		}
		return validateProjectDevelopment(c.API.Development)
	}
	seen := map[flow.ScopeTaskRef]bool{}
	for _, task := range c.Tasks {
		ref := flow.ScopeTaskRef{Goal: task.Goal, Task: task.Task}
		if seen[ref] || task.Goal == "" || task.Task == "" {
			return errors.New("unique Goal/Task bindings required")
		}
		seen[ref] = true
		if err := validateSessionTask(c, task); err != nil {
			return err
		}
	}
	return nil
}

func validateSessionTask(c DevelopmentSessionConfig, task DevelopmentTaskConfig) error {
	if err := validateSessionPaths(task); err != nil {
		return err
	}
	for stage, binding := range task.Stages {
		d := binding.Development
		if d == nil || d.Stage != stage || binding.ExecutorKey == "" {
			return errors.New("explicit stage executor required")
		}
		if binding.Crew.Project != "" && string(binding.Crew.Project) != string(c.API.Project) {
			return errors.New("binding Project mismatch")
		}
		for _, path := range []string{d.GitRepository, d.WorktreeRoot, binding.Execution.Scratch} {
			if !filepath.IsAbs(path) {
				return errors.New("absolute source, worktree and scratch paths required")
			}
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				return errors.New("configured directories must already exist")
			}
		}
		if stage == flow.DevelopmentGate && !filepath.IsAbs(task.GoExecutable) {
			return errors.New("absolute Gate toolchain required")
		}
	}
	return nil
}

func validateSessionPaths(task DevelopmentTaskConfig) error {
	first, ok := task.Stages[flow.DevelopmentImplement]
	if !ok || first.Development == nil {
		return errors.New("Implement binding required")
	}
	d := first.Development
	for _, b := range task.Stages {
		if b.Development == nil {
			return errors.New("development binding required")
		}
		other := b.Development
		if other.GitRepository != d.GitRepository || other.WorktreeRoot != d.WorktreeRoot || other.IntegrationGitTarget != d.IntegrationGitTarget || b.Execution.Scratch != first.Execution.Scratch {
			return errors.New("Task stages must share pinned source, allocation and scratch roots and target")
		}
	}
	for _, path := range []string{d.GitRepository, d.WorktreeRoot, first.Execution.Scratch} {
		physical, err := filepath.EvalSymlinks(path)
		if err != nil || physical != filepath.Clean(path) {
			return errors.New("physical paths required")
		}
	}
	pinned, err := studio.PinIntegrationGitTarget(context.Background(), d.IntegrationGitTarget.RepositoryRefKey, d.IntegrationGitTarget.GitRepository, d.IntegrationGitTarget.BranchRef)
	if err != nil {
		return err
	}
	if pinned != d.IntegrationGitTarget {
		return errors.New("integration target pin changed")
	}
	return nil
}

// RunDevelopmentSessionFile delivers the ephemeral bearer only to an explicitly
// supplied trusted pipe. The ordinary output stream contains the public origin.
// The caller must never use a log/file as the trusted channel.
func RunDevelopmentSessionFile(ctx context.Context, config Config, path string, trusted io.Writer, output io.Writer) error {
	c, err := readSessionConfig(path)
	if err != nil {
		return err
	}
	server, token, err := StartDevelopmentSession(ctx, config, c)
	if err != nil {
		return err
	}
	defer server.Close()
	if err = json.NewEncoder(trusted).Encode(struct{ Origin, Bearer string }{server.Origin, token}); err != nil {
		return errors.New("trusted session delivery failed")
	}
	if _, err = fmt.Fprintln(output, server.Origin); err != nil {
		return err
	}
	<-ctx.Done()
	return server.Close()
}
