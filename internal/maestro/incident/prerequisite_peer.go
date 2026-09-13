package incident

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func (p *processFlowPeer) RedesignPrerequisite(ctx context.Context, c flow.RedesignPrerequisiteCommand) (out flow.ResumeReceipt, err error) {
	err = p.call(ctx, "prerequisite/redesign", c, &out)
	return
}

func (p *processFlowPeer) QueryPrerequisites(ctx context.Context, project flow.ProjectKey) (out []flow.PrerequisiteQuery, err error) {
	err = p.call(ctx, "prerequisite/query", struct{ Project flow.ProjectKey }{project}, &out)
	return
}
func (p *processFlowPeer) RequestPrerequisiteAnalysis(ctx context.Context, c flow.PrerequisiteRequest) (out flow.PrerequisiteReceipt, err error) {
	err = p.call(ctx, "prerequisite/analysis", c, &out)
	return
}
func (p *processFlowPeer) ApplyPrerequisite(ctx context.Context, c flow.PrerequisiteCommand) (out flow.PrerequisiteReceipt, err error) {
	err = p.call(ctx, "prerequisite/apply", c, &out)
	return
}
func (p *processFlowPeer) ReleasePrerequisite(ctx context.Context, c flow.PrerequisiteRequest) (out flow.ResumeReceipt, err error) {
	err = p.call(ctx, "prerequisite/release", c, &out)
	return
}
