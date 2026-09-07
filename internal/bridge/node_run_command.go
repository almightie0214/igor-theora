package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// NodeRunCommand is trusted local operator configuration, never a model Tool.
// Optional setup uses each owner's ordinary commands. It contains no credentials.
type NodeRunCommand struct {
	Graph      *flow.PublishCommand
	Crew       *crew.PublishCommand
	Rotation   *studio.RotationCommand
	CallRoutes []struct {
		Route  flow.CallRoute
		Limits flow.CallLimits
	}
	Claim   flow.ClaimCommand
	Resume  *flow.ResumeParkedCommand
	Binding AgentBinding
}

// RunNodeRun opens one exclusive foreground Bridge session, consumes one fresh
// Flow claim, and drains settlement before shutdown. No scheduler is implied.
func RunNodeRun(ctx context.Context, config Config, command NodeRunCommand) (flow.SettleReceipt, error) {
	runtime, err := openRuntime(ctx, config)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	defer runtime.Close()
	return runtime.runNodeRun(ctx, command)
}

func (runtime *bridgeRuntime) runNodeRun(ctx context.Context, c NodeRunCommand) (flow.SettleReceipt, error) {
	if c.Rotation != nil {
		if _, err := runtime.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "local-operator", Administrator: true}, *c.Rotation); err != nil {
			return flow.SettleReceipt{}, err
		}
	}
	for _, route := range c.CallRoutes {
		if err := runtime.root.flow.ConfigureCallRoute(ctx, route.Route, route.Limits); err != nil {
			return flow.SettleReceipt{}, err
		}
	}
	if c.Crew != nil {
		revision, err := runtime.root.crew.Publish(ctx, *c.Crew)
		if err != nil {
			return flow.SettleReceipt{}, err
		}
		c.Binding.Crew.Project = c.Crew.Project
		c.Binding.Crew.Revision, c.Binding.Crew.ConfigDigest = revision.Revision, revision.Digest
	}
	if c.Graph != nil {
		if _, err := runtime.root.flow.Publish(ctx, *c.Graph); err != nil {
			return flow.SettleReceipt{}, err
		}
	}
	if c.Resume != nil {
		if _, err := runtime.root.flow.ResumeParked(ctx, *c.Resume); err != nil {
			return flow.SettleReceipt{}, err
		}
	}
	return runtime.agents.DispatchNext(ctx, c.Claim, c.Binding)
}

// RunNodeRunFile accepts a bounded exact JSON configuration from the OS user.
// Login is a separate operator session; this command never imports native auth.
func RunNodeRunFile(ctx context.Context, config Config, path string, output io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 4<<20 {
		return errors.New("NodeRun configuration exceeds 4 MiB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var command NodeRunCommand
	if err = d.Decode(&command); err != nil {
		return err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return errors.New("expected one NodeRun configuration")
	}
	result, err := RunNodeRun(ctx, config, command)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(result)
}
