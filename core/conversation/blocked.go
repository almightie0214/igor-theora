package conversation

import (
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// describeBlocked uses the checked target where it names the action. For opaque calls keep only their inputs for
// the explanation: a refusal is not permission to read files or follow a script on disk.
func (s *Step) describeBlocked(p Pending) {
	switch {
	case p.Action == "shell":
		s.toExplain = p.shellDeed()
	case p.Action == "mcp":
		s.toExplain = p.mcpDeed()
	case p.Action == "write":
		s.Brief = lang.Say("‘%s’ 파일 변경", filepath.Base(p.Target))
	case p.Tool == pushTool:
		s.Brief = lang.Say("변경 내용을 원격 저장소에 올리기 · %s", p.Target)
	case p.Action == browserTool:
		s.Brief = p.does
	}
	s.Brief = store.Line(s.Brief, 120)
}

// recordBlocked lets the conversation continue without waiting for the description. The original input, decision and
// grant always belong to the recorded call, never to what the model says about it.
func (l *live) recordBlocked(s *Step) error {
	id := l.c.ID
	event, err := l.Store.BlockedTool(id, s.Name, s)
	if err != nil {
		return err
	}
	deed := *s.toExplain
	l.wg.Go(func() {
		brief, err := l.backgroundJudge().Brief(l.ctx, deed)
		if l.ctx.Err() != nil {
			return
		}
		var failure string
		if err != nil {
			failure = store.Line(err.Error(), 240)
		}
		if err := l.Store.DescribeTool(id, event, store.Line(brief, 120), failure); err != nil {
			l.Report(lang.Errorf("작업 설명을 저장하지 못함"), err)
			return
		}
		l.Listed(id)
	})
	return nil
}
