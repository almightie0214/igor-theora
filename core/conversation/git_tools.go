package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

// A model reaches origin with these two only, for its shell has no login of the person's. It names neither an address nor
// an option.
const pushTool, fetchTool = "git_push", "git_fetch"

func (l *live) gitTools() []session.HarnessTool {
	return []session.HarnessTool{
		harness(pushTool, lang.Say("작업 폴더의 지금 브랜치를 origin의 같은 이름으로 올린다(push). 원격의 커밋을 덮어쓰지 않는다."), map[string]any{}, []string{}, l.gitPush),
		harness(fetchTool, lang.Say("origin의 브랜치들을 읽어 origin/ 이름들을 새로 고친다(fetch). 파일과 지금 브랜치는 그대로다."), map[string]any{}, []string{}, l.gitFetch),
	}
}

// permitPush decides on the push that git_push would do now, and keeps it for that.
func (l *live) permitPush(ctx context.Context, p Pending) (string, error) {
	l.letGo = letGo{}
	x, err := indexOf(l.c.Folder)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	out, address, err := x.sends(ctx)
	var commits []Commit
	if err == nil && out != nil {
		commits, err = lastCommits(ctx, x.top, 20, out.span()...)
	}
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "error: " + err.Error(), nil
	case out == nil:
		return "error: " + lang.Say("올릴 것이 없다. 지금 브랜치의 커밋이 이미 origin에 있거나, 브랜치 위가 아니거나, origin이 없다."), nil
	}
	titles := make([]string, len(commits))
	for i, c := range commits {
		titles[i] = c.ID + " " + c.Title
	}
	l.step.Target, l.step.Commits = out.Branch, out.Count
	p.Target, p.arguments = out.Place+" · "+out.Branch, ""
	p.Summary = p.Target + "\n\n" + strings.Join(titles[:min(3, len(titles))], "\n")
	if out.New {
		p.Summary = strings.Replace(p.Summary, "\n", " · "+lang.Say("새 브랜치")+"\n", 1)
	}
	if more := out.Count - 3; more > 0 {
		p.Summary += "\n" + lang.Say("외 %d개", more)
	}
	p.Request = fingerprint(p.Tool, address, out.Branch)
	p.asks = lang.Say("커밋 %d개를 %s에 올려도 될까요?", out.Count, out.Place)
	args, err := json.Marshal(map[string]any{"address": gitops.ShownAddress(address), "branch": out.Branch, "new_branch": out.New, "commits": titles})
	if err != nil {
		return "", err
	}
	refused, err := l.permitAsked(ctx, p, fingerprint(p.Request, out.Commit), args)
	if refused == "" && err == nil {
		l.letGo = letGo{out.Place, out.Branch, out.Commit, address}
	}
	return l.step.blocked(refused, err)
}

func (l *live) gitPush(ctx context.Context, _ json.RawMessage) (string, error) {
	let := l.letGo
	l.letGo = letGo{}
	if err := l.stillLet(); err != nil {
		return "", err
	}
	x, err := indexOf(l.c.Folder)
	if err != nil {
		return "", err
	}
	end, why, err := l.push(ctx, x, l.c.Folder, let)
	switch {
	case errors.Is(err, ErrStale) || errors.Is(err, ErrMoved):
		return "", lang.Errorf("허락받은 뒤에 브랜치나 커밋, origin의 주소가 바뀌어 올리지 않았다. 다시 부르면 지금 것으로 다시 정한다.")
	case err != nil:
		return "", err
	case end.Stopped:
		return "", lang.Errorf("사람이 멈춰서 올리지 못했다.")
	case why != nil:
		return "", errors.New(why.forModel(let.branch))
	}
	return lang.Say("origin의 %s에 올림. 마지막 커밋 %s", let.branch, let.commit), nil
}

// forModel tells a model why a push or a fetch did not go through, and what it can do.
func (r *Refusal) forModel(branch string) string {
	switch r.Why {
	case "split":
		var titles strings.Builder
		for _, c := range r.Others.Commits {
			titles.WriteString("\n" + c.ID + " " + c.Title)
		}
		return lang.Say("origin의 %s에 여기에 없는 커밋이 %d개 있어 올리지 못했다. 덮어쓸 수는 없다. 사람이 합치라고 했으면 셸의 git merge로 origin/%s를 합치고 확인한 뒤 다시 올린다. 아니면 사람에게 묻는다.%s",
			branch, r.Others.Count, branch, titles.String())
	case "taken":
		return lang.Say("원격에 %s라는 다른 브랜치가 이미 있어 올리지 못했다. 다른 이름의 브랜치를 만들어 올릴지 사람에게 묻는다.", branch)
	case "login":
		return lang.Say("%s에 로그인하지 못했다. 다시 부르지 말고, 터미널에서 같은 일을 한 번 해 로그인하라고 사람에게 알린다.\n%s", r.Place, r.Said)
	case "hook":
		return lang.Say("저장소의 pre-push 훅이 막았다.\n%s", r.Said)
	case "refused":
		return lang.Say("원격이 거절했다.\n%s", r.Said)
	}
	return r.Said
}

// permitFetch lets it read origin without asking, but not from an address that a model may have written: what it says there
// would reach whoever it names. The shell asks of each host that it goes to.
func (l *live) permitFetch(ctx context.Context, p Pending) (string, error) {
	l.letGo = letGo{}
	own, err := gitops.OwnOrigin(ctx, l.c.Folder, l.c.Project)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if !own {
		return l.step.blocked("error: "+lang.Say("origin의 주소가 모델이 쓸 수 있던 설정 파일에 적혀 있어 사람의 로그인으로 읽지 않았다. 셸에서 git fetch를 쓴다."), nil)
	}
	x, err := indexOf(l.c.Folder)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	place, err := x.place(ctx)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	refused, err := l.permitCall(ctx, p)
	if refused == "" && err == nil {
		l.letGo = letGo{place: place}
	}
	return refused, err
}

func (l *live) gitFetch(ctx context.Context, _ json.RawMessage) (string, error) {
	let := l.letGo
	l.letGo = letGo{}
	if err := l.stillLet(); err != nil {
		return "", err
	}
	x, err := indexOf(l.c.Folder)
	if err != nil {
		return "", err
	}
	var said string
	var failure error
	err = l.carryOut(ctx, x, l.c.Folder, receiving, func(life context.Context, w *gitWork) (gitFailure, error) {
		defer context.AfterFunc(ctx, w.stop)()
		err := x.fetch(life, w, let.place, "*")
		said = w.said()
		if err != nil {
			failure = errors.New(l.unfetched(let.place, said, err).forModel(""))
		}
		return gitFailure{}, nil
	})
	if err != nil {
		return "", err
	}
	return cmp.Or(said, lang.Say("origin에 새것이 없다.")), failure
}
