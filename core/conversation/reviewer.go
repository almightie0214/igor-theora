package conversation

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

var reviewContract = lang.Load("review.md")

// What a reviewer is given at most: of the patch at the start, and of one file or change that it asks for.
const (
	reviewPatch = 128 << 10
	reviewLines = 600
	reviewRead  = 48 << 10
)

// reviewer is a model that reads a comparison. It hears nothing of the conversation, and only reads.
type reviewer struct {
	*Engine
	c      store.Conversation
	folder string
	d      difference
	files  []ChangedFile
	room   int // how many bytes it can still read, below 0 when nobody knows
	found  *Review
}

func (r *reviewer) run(ctx context.Context, model session.Provider, window int, record func(session.Event)) error {
	if err := r.WaitForFolders(ctx); err != nil {
		return err
	}
	r.room = -1
	limit := reviewPatch
	if window > 0 {
		// A token is four bytes of code or so. What is read takes half of the window, and the patch half of that.
		r.room = 2 * window
		limit = min(limit, window)
	}
	brief, err := r.brief(ctx, limit)
	if err != nil {
		return err
	}
	dir := filepath.Join(r.c.Dir, reviewFolder)
	if err := r.clear(dir); err != nil { // an earlier console may have left one
		return err
	}
	s := session.Session{Provider: model, Contract: reviewContract.Text(), Brief: brief, Tools: session.Tools{Harness: r.tools()}, Record: record}
	reason, err := isolated(ctx, r.Worker, dir, s)
	if err == nil {
		err = reported(reason)
	}
	r.clear(dir) // what stays is tried again and stands in the settings
	return err
}

// clear removes the folder of a review.
func (r *reviewer) clear(dir string) error {
	r.folderMu.Lock()
	defer r.folderMu.Unlock()
	_, was := r.staleFolders[dir]
	r.removeStaleFolder(dir)
	_, left := r.staleFolders[dir]
	if was != left && r.CleanupChanged != nil {
		r.CleanupChanged()
	}
	if left {
		return lang.Errorf("지난 검토의 폴더를 지우지 못함: %s", dir)
	}
	return nil
}

func (r *reviewer) brief(ctx context.Context, limit int) (string, error) {
	rules, err := r.projectRules(r.c)
	if err != nil {
		return "", err
	}
	patch, err := r.patchFor(ctx, r.c, r.d, r.files, limit)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "language: %s\n\nchanges:\n%s\n", lang.Current().Name(), strings.Join(countLines(r.files), "\n"))
	if rules != "" {
		fmt.Fprintf(&out, "\nrules (AGENTS.md):\n%s\n", rules)
	}
	fmt.Fprintf(&out, "\npatch:\n%s", patch)
	r.took(out.Len())
	return out.String(), nil
}

func (r *reviewer) took(n int) {
	if r.room >= 0 {
		r.room = max(0, r.room-n)
	}
}

func (r *reviewer) tools() []session.HarnessTool {
	str, num := map[string]string{"type": "string"}, map[string]string{"type": "integer"}
	reading := func(name, description string, props map[string]any, required []string, run func(context.Context, json.RawMessage) (string, error)) session.HarnessTool {
		return harness(name, description, props, required, func(ctx context.Context, raw json.RawMessage) (string, error) {
			if r.room == 0 {
				return "", lang.Errorf("더 읽을 자리가 없음. 지금까지 본 것으로 review를 불러 끝낼 것")
			}
			text, err := run(ctx, raw)
			r.took(len(text))
			return text, err
		})
	}
	return []session.HarnessTool{
		reading("change", lang.Say("바뀐 파일 하나의 patch를 읽는다."), map[string]any{"path": str}, []string{"path"}, r.change),
		reading("read_file", lang.Say("파일을 줄 번호와 함께 읽는다. 바뀐 파일은 바뀐 뒤의 내용이다. 한 번에 600줄까지다."), map[string]any{"path": str, "start_line": num, "end_line": num}, []string{"path"}, r.read),
		reading("search_files", lang.Say("프로젝트의 파일에서 정규식을 찾는다. path는 폴더나 파일, glob은 파일 이름 모양이다."), map[string]any{"pattern": str, "path": str, "glob": str, "context_lines": num}, []string{"pattern"}, r.search),
		r.report(),
	}
}

func (r *reviewer) mayRead(path string) error {
	if ok, err := r.readable(r.c, path); err != nil || ok {
		return err
	}
	return lang.Errorf("권한 규칙이 이 파일을 읽지 못하게 함")
}

func (r *reviewer) changed(path string) bool {
	return slices.ContainsFunc(r.files, func(f ChangedFile) bool { return f.Path == path })
}

func (r *reviewer) change(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct{ Path string }
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", err
	}
	path := permission.Absolute(r.folder, r.Profile, a.Path)
	name := displayPath(r.folder, path)
	if !r.changed(name) {
		return "", lang.Errorf("바뀐 파일이 아님: %s", name)
	}
	if err := r.mayRead(path); err != nil {
		return "", err
	}
	return r.changeFor(ctx, r.c, r.d, name, reviewRead)
}

func (r *reviewer) read(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Path  string
		First int `json:"start_line"`
		Last  int `json:"end_line"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", err
	}
	path := permission.Absolute(r.folder, r.Profile, a.Path)
	if err := r.mayRead(path); err != nil {
		return "", err
	}
	var data []byte
	if name := displayPath(r.folder, path); r.changed(name) {
		// As the comparison has it: a commit or a turn may have been followed by others.
		after, err := r.d.side(ctx, name, true)
		if errors.Is(err, os.ErrNotExist) {
			return "", lang.Errorf("지운 파일임. 지운 내용은 change로 읽을 것")
		}
		if err != nil {
			return "", err
		}
		data = after
	} else {
		file, err := readCapped(path, readLimit)
		if err != nil {
			return "", err
		}
		if file.Size > readLimit {
			return "", errTooLarge
		}
		data = file.Data
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", lang.Errorf("글이 아닌 파일")
	}
	return numbered(string(data), max(1, a.First), a.Last), nil
}

// numbered gives some lines of a text with their numbers.
func numbered(text string, first, last int) string {
	var out strings.Builder
	n := 0
	for line := range strings.Lines(text) {
		if n++; n < first {
			continue
		}
		if last > 0 && n > last {
			break
		}
		if n-first >= reviewLines || out.Len()+len(line) > reviewRead {
			fmt.Fprintln(&out, lang.Say("… cut before line %d", n))
			break
		}
		fmt.Fprintf(&out, "%d:%s\n", n, strings.TrimRight(line, "\r\n"))
	}
	return out.String()
}

func (r *reviewer) search(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Pattern, Path, Glob string
		Around              int `json:"context_lines"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", err
	}
	path := permission.Absolute(r.folder, r.Profile, cmp.Or(a.Path, "."))
	if err := r.mayRead(path); err != nil {
		return "", err
	}
	hits, err := search(ctx, r.folder, r.Profile, a.Pattern, path, a.Glob, min(max(a.Around, 0), 10), 0, func(name string) (bool, error) { return r.readable(r.c, name) })
	if err != nil {
		return "", err
	}
	return hits.String(), nil
}

// reviewReport is what the model ends a review with.
type reviewReport struct {
	Summary string   `json:"summary"`
	Order   []string `json:"order"`
	Files   []struct {
		Path       string `json:"path"`
		About      string `json:"about"`
		Mechanical bool   `json:"mechanical"`
	} `json:"files"`
	Findings []Finding `json:"findings"`
}

func (r *reviewer) report() session.HarnessTool {
	str := map[string]string{"type": "string"}
	file := object(map[string]any{"path": str, "about": str, "mechanical": map[string]string{"type": "boolean"}}, "path", "about", "mechanical")
	finding := object(map[string]any{"path": str, "line": map[string]string{"type": "integer"}, "level": map[string]any{"type": "string", "enum": findingLevels}, "text": str}, "path", "line", "level", "text")
	schema, _ := json.Marshal(object(map[string]any{"summary": str, "order": array(str), "files": array(file), "findings": array(finding)}, "summary", "order", "files", "findings"))
	return session.HarnessTool{ToolSpec: codex.ToolSpec{Name: "review", Description: lang.Say("검토한 것을 보고하고 끝낸다."), Parameters: schema}, Run: func(ctx context.Context, raw json.RawMessage) (session.ToolResult, error) {
		found, err := r.accept(ctx, raw)
		if ctx.Err() != nil {
			return session.ToolResult{}, ctx.Err()
		}
		if err != nil {
			return session.ToolResult{Failed: true, Text: "error: " + err.Error()}, nil
		}
		r.found = found
		return session.ToolResult{Text: "ok", End: session.Reported}, nil
	}}
}

// accept checks that every place a report names is one the screen has.
func (r *reviewer) accept(ctx context.Context, raw json.RawMessage) (*Review, error) {
	var in reviewReport
	read := json.NewDecoder(bytes.NewReader(raw))
	read.DisallowUnknownFields()
	if err := read.Decode(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Summary) == "" {
		return nil, lang.Errorf("summary가 필요함")
	}
	out := &Review{Summary: in.Summary, Order: []string{}, Files: make(map[string]ReviewedFile, len(r.files)), Findings: []Finding{}}
	for _, f := range r.files {
		out.Files[f.Path] = ReviewedFile{Sum: f.Sum}
	}
	place := func(path string) (string, error) {
		name := displayPath(r.folder, permission.Absolute(r.folder, r.Profile, path))
		if _, ok := out.Files[name]; !ok {
			return "", lang.Errorf("바뀐 파일이 아님: %s", path)
		}
		return name, nil
	}
	for _, path := range in.Order {
		name, err := place(path)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out.Order, name) {
			out.Order = append(out.Order, name)
		}
	}
	for _, f := range in.Files {
		name, err := place(f.Path)
		if err != nil {
			return nil, err
		}
		out.Files[name] = ReviewedFile{out.Files[name].Sum, f.About, f.Mechanical}
	}
	for _, f := range in.Findings {
		name, err := place(f.Path)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(findingLevels, f.Level) || strings.TrimSpace(f.Text) == "" {
			return nil, lang.Errorf("%s: level은 %s 가운데 하나이고 text가 필요함", name, strings.Join(findingLevels, ", "))
		}
		f.Path, f.State = name, ""
		if err := r.quote(ctx, &f); err != nil {
			return nil, err
		}
		out.Findings = append(out.Findings, f)
	}
	return out, nil
}

// quote takes the line that a finding is on from the file after the change. In a file without lines it is on all of it.
func (r *reviewer) quote(ctx context.Context, f *Finding) error {
	f.Quote = ""
	if f.Line == 0 {
		return nil
	}
	lines, err := r.d.lines(ctx, f.Path)
	if err != nil {
		return err
	}
	n := 0
	for _, l := range lines.lines {
		if l.Kind == '-' {
			continue
		}
		if n++; n == f.Line {
			f.Quote = store.Cut(strings.TrimRight(l.Text, "\r\n"), 1000)
			return nil
		}
	}
	if n > 0 {
		return lang.Errorf("%s에는 %d줄까지 있음", f.Path, n)
	}
	f.Line = 0
	return nil
}
