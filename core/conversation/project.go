package conversation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) resolveProject(ctx context.Context, path string) (string, string, error) {
	if strings.TrimSpace(path) == "" {
		return "", "", lang.Errorf("프로젝트 폴더를 지정하세요")
	}
	path, err := existingFolder(path)
	if err != nil {
		return "", "", err
	}
	key := fileio.NormalizedPath(path)
	git, err := gitops.HasGit(path)
	if err != nil {
		return "", "", err
	}
	if git {
		branch, err := e.knownBranch(key)
		if !errors.Is(err, os.ErrNotExist) {
			return key, branch, err
		}
	}
	// Other projects do not wait for the disk of this one.
	cmd, err := gitops.ProjectCommand(ctx, path, "rev-parse", "--show-toplevel", "--path-format=absolute", "--git-path", "HEAD")
	if err != nil {
		return "", "", err
	}
	out, err := cmd.Output()
	if err != nil {
		if gitops.NotRepository(err) && !git {
			return key, "", nil
		}
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			err = gitops.CommandError(cmd.Args[1:], err, exit.Stderr)
		}
		return "", "", lang.Errorf("Git 작업 폴더를 확인할 수 없음 (%s): %w", path, err)
	}
	lines := strings.Split(string(out), "\n")
	if len(lines) != 3 { // One for each path and the end, or a folder's name has such a sign.
		return "", "", lang.Errorf("Git HEAD 경로를 찾을 수 없음")
	}
	// Preserve the registered project spelling when it is a linked directory.
	if !git {
		key = fileio.NormalizedPath(lines[0])
	}
	e.projects.Lock()
	e.heads[key] = lines[1]
	e.projects.Unlock()
	branch, err := e.knownBranch(key)
	return key, branch, err
}

// knownBranch reads the branch of a project from where its HEAD was found before.
func (e *Engine) knownBranch(project string) (string, error) {
	e.projects.Lock()
	defer e.projects.Unlock()
	head := e.heads[project]
	if head == "" {
		return "", os.ErrNotExist
	}
	return currentBranch(head)
}

// ofProject tells whether the conversations of a folder are of the project. Those without a project, each in a folder of its
// own, are of one.
func (e *Engine) ofProject(project string) func(folder string) bool {
	return func(folder string) bool {
		return folder == project || config.IsPlayground(e.Profile, folder) && (project == "" || config.IsPlayground(e.Profile, project))
	}
}

// Defaults is the mode and the model that a new conversation begins with in a folder, or without a project if it is empty.
func (e *Engine) Defaults(ctx context.Context, folder string) (mode string, model *config.ChatTarget, err error) {
	if folder != "" {
		if folder, _, err = e.resolveProject(ctx, folder); err != nil {
			return "", nil, err
		}
	}
	return e.Store.ConversationDefaults(e.ofProject(folder))
}

func existingFolder(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		err = lang.Errorf("프로젝트 폴더를 찾을 수 없음 · %s", path)
	case err == nil && !info.IsDir():
		err = lang.Errorf("프로젝트 폴더가 아님: %s", path)
	}
	return path, err
}

// ProjectBranch is the project that a folder belongs to, as its conversations name it, and the branch it is on.
func (e *Engine) ProjectBranch(ctx context.Context, path string) (project, branch string, err error) {
	return e.resolveProject(ctx, path)
}

var contractNames = []string{"AGENTS.md", "CLAUDE.md"}

func localContract(repo string) (name, text, digest string, err error) {
	for _, name := range contractNames {
		path := filepath.Join(repo, name)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			continue
		}
		if err != nil {
			return "", "", "", err
		}
		f, err := os.Open(path)
		if err != nil {
			return "", "", "", err
		}
		h := sha256.New()
		text, err := readContractPreview(io.TeeReader(f, h))
		_, restErr := io.Copy(h, f)
		return name, text, hex.EncodeToString(h.Sum(nil)), errors.Join(err, restErr, f.Close())
	}
	return "", "", "", nil
}

const contractLimit = 16 << 10

func readContractPreview(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, contractLimit+1))
	if err != nil {
		return "", err
	}
	if len(data) > contractLimit {
		return strings.ToValidUTF8(string(data[:contractLimit]), "") + "\n… " + lang.Say("(앞부분만 표시)"), nil
	}
	return string(data), nil
}
func currentBranch(head string) (string, error) {
	data, err := os.ReadFile(head)
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(branch, "ref: refs/heads/"); ok {
		if ref == "" {
			return "", lang.Errorf("Git HEAD 형식 오류")
		}
		branch = ref
	} else {
		if len(branch) != 40 && len(branch) != 64 {
			return "", lang.Errorf("Git HEAD 형식 오류")
		}
		if _, err := hex.DecodeString(branch); err != nil {
			return "", lang.Errorf("Git HEAD 형식 오류")
		}
		branch = branch[:12]
	}
	return branch, nil
}

// firstInput is what the assistant reads before the first word, with what each stretch of it came from.
type firstInput struct {
	text     strings.Builder
	sections []session.Section
	leftOut  []session.LeftOut
}

func (f *firstInput) add(kind, name, text string) {
	if text != "" {
		f.text.WriteString(text)
		f.sections = append(f.sections, session.Section{Kind: kind, Name: name, Bytes: len(text)})
	}
}

// keepOut notes what the person kept out.
func (f *firstInput) keepOut(names store.LeftOut) {
	for _, name := range names {
		kind := name
		if server, ok := strings.CutPrefix(name, store.LeftServer); ok {
			kind, name = "server", server
		} else {
			name = ""
		}
		f.leftOut = append(f.leftOut, session.LeftOut{Kind: kind, Name: name, Why: "person"})
	}
}

// read takes a file in whole. One that a rule bars is told apart from one that is not there.
func (l *live) read(f *firstInput, kind, name, path string) (text string, missing bool, err error) {
	text, missing, barred, err := l.optionalText(path)
	if barred {
		f.leftOut = append(f.leftOut, session.LeftOut{Kind: kind, Name: name, Why: "rule"})
	}
	return text, missing, err
}

// writeFirstInput gives a new conversation its first input, but for what its plugins add.
func (l *live) writeFirstInput(branch string, s *session.Session, f *firstInput) error {
	home := l.Home
	if err := os.MkdirAll(filepath.Join(home, "memory"), 0700); err != nil {
		return err
	}
	where, err := l.projectInput(branch, s, f)
	if err != nil {
		return err
	}
	user, project := userMemoryPath(home), projectMemoryPath(filepath.Dir(filepath.Dir(l.c.Dir)))
	if f.keepOut(l.leftOut); l.leftOut.Has(store.LeftMemory) {
		f.add("project", "", where+lang.Say("사람이 이 대화에서 기억을 뺐다. 찾아 읽지 않는다. 기억해 달라고 하면 사용자 기억은 %s, 프로젝트 기억은 %s에 쓴다.\n", user, project))
		return nil
	}
	f.add("project", "", where)
	for _, p := range []struct{ kind, title, path string }{{"user_memory", lang.Say("사용자 기억"), user}, {"project_memory", lang.Say("프로젝트 기억"), project}} {
		body, missing, err := l.read(f, p.kind, "", p.path)
		if err != nil {
			return err
		}
		text := lang.Say("%s 경로 %s\n", p.title, p.path)
		if body != "" {
			text += "# " + p.title + "\n" + body + "\n"
		} else if missing {
			text += lang.Say("(%s 파일 없음; 읽을 필요 없음)\n", p.title)
		}
		f.add(p.kind, "", text)
	}
	return nil
}

// projectInput tells where a session of the conversation works, and gives it the instructions of the project.
func (l *live) projectInput(branch string, s *session.Session, f *firstInput) (string, error) {
	c := l.c
	var b strings.Builder
	b.WriteString(lang.Say("프로젝트 %s\n경로 %s\n", filepath.Base(c.Project), c.Project))
	if branch != "" && c.Worktree == nil { // The last part tells of a worktree.
		b.WriteString(lang.Say("브랜치 %s\n", branch))
	}
	b.WriteString(lang.Say("언어 %s\n", lang.Current()))
	if c.Task != "" {
		b.WriteString(lang.Say("연결된 Task %s\n", c.Task))
	}
	for i, text := range []*string{&s.AgentsMD, &s.ClaudeMD} {
		name := contractNames[i]
		body, missing, err := l.read(f, "file", name, filepath.Join(c.Folder, name))
		if err != nil {
			return "", err
		}
		if *text = body; missing {
			b.WriteString(lang.Say("(%s 파일 없음; 읽을 필요 없음)\n", name))
		}
	}
	return b.String(), nil
}

func (l *live) optionalText(path string) (text string, missing, barred bool, err error) {
	l.settings.Lock()
	rules, err := l.loadRules()
	l.settings.Unlock()
	if err != nil {
		return "", false, false, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", true, false, nil
	}
	if rules.Decide(placeOf(l.c), l.c.Mode, "read", path).Effect != "allow" {
		return "", false, true, nil
	}
	b, err := fileio.ReadFile(path)
	return string(b), false, false, err
}

func (l *live) assistantContract() string {
	text := strings.NewReplacer("{{planMark}}", planMark(), "{{other}}", otherOption(lang.Current()), "{{writeOwn}}", writeOwn(lang.Current()), "{{recommended}}", recommended()).Replace(contract.Text())
	if l.hands() {
		text += "\n" + delegating.Text()
	}
	return text + "\n" + l.placeAdvice()
}

// placeAdvice tells a model what its commands run under, and of a folder that is no project.
func (l *live) placeAdvice() string {
	advice := sandbox.ShellAdvice()
	if l.currentMode() == "full" {
		advice = lang.Say("전체 권한 모드다. 셸과 write·edit는 격리 없이 사용자 권한으로 실행한다. 셸과 프로젝트 밖 쓰기는 허락 판단 모델의 검토를 거친다.")
	}
	if config.IsPlayground(l.Profile, l.c.Project) {
		advice += "\n" + playgroundAdvice()
	}
	return advice
}

// playgroundAdvice tells the model of a folder that is no project.
func playgroundAdvice() string {
	return lang.Say("이 대화는 프로젝트 없이 시작했다. 작업 폴더는 이 대화 전용으로 만든 빈 Git 저장소이고 새 파일과 실험은 여기에 둔다. 사람이 다른 폴더나 프로젝트의 파일을 고쳐 달라고 하면 그 폴더의 절대 경로로 read·search·write·edit를 쓰고, 셸은 dir에 그 폴더를 준다. 그 폴더나 상위 폴더에 AGENTS.md나 CLAUDE.md가 있으면 먼저 읽고 따른다. 작업 폴더 밖 쓰기는 권한 모드에 따라 사람에게 묻거나 허락 판단 모델이 확인한다.")
}
