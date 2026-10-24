package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

type checkDefinition struct {
	RunAllow [][]string `json:"run_allow"`
	Serve    *struct {
		Argv []string `json:"argv"`
		URL  string   `json:"url"`
	} `json:"serve,omitempty"`
	Timeout string `json:"timeout,omitempty"`
}

type checkResult struct {
	Goal  string            `json:"goal"`
	Items []agent.CheckItem `json:"items"`
}

func readCheckDefinition(tree string) (checkDefinition, error) {
	def := checkDefinition{Timeout: "30m"}
	data, err := os.ReadFile(filepath.Join(tree, "theora.check.json"))
	if err != nil {
		return def, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return def, fmt.Errorf("decode check definition: %w", err)
		}
		if token == nil {
			return def, errors.New("check definition values must not be null")
		}
	}
	decoder = json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&def); err != nil {
		return def, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return def, errors.New("check definition requires exactly one JSON object")
	}
	return def, def.validate()
}

func (def checkDefinition) validate() error {
	if def.RunAllow == nil {
		return errors.New("check definition requires run_allow")
	}
	commands := append([][]string(nil), def.RunAllow...)
	if def.Serve != nil {
		commands = append(commands, def.Serve.Argv)
		u, err := url.Parse(strings.ReplaceAll(def.Serve.URL, "{port}", "1"))
		if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			return errors.New("serve.url must be an absolute HTTP URL without credentials")
		}
	}
	if duration, err := time.ParseDuration(def.Timeout); err != nil || duration <= 0 {
		return errors.New("check timeout must be a positive duration")
	}
	return checkArgv(commands)
}

func checkArgv(commands [][]string) error {
	for _, argv := range commands {
		if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
			return errors.New("check argv requires an executable")
		}
		for _, arg := range argv {
			if strings.ContainsRune(arg, 0) {
				return errors.New("check argv must not contain NUL")
			}
		}
	}
	return nil
}

func (e *Engine) checkPacket(ctx context.Context, goal string, def checkDefinition) (string, error) {
	registered, err := e.maestroGoal(ctx, goal)
	if err != nil {
		return "", err
	}
	tasks, err := e.deps.Store.Tasks(ctx, goal)
	if err != nil {
		return "", err
	}
	definition, err := json.Marshal(def)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# Goal\n%s\n\nRegistered Goal JSON:\n%s\n\n# Design\n%s\n\n# Merged commits\n", goal, registered.JSON, registered.Design)
	for _, task := range tasks {
		fmt.Fprintf(&out, "- %s: %s\n", task.ID, task.MergedCommit)
	}
	fmt.Fprintf(&out, "\n# Check definition\n%s\n", definition)
	prior, err := e.checkPrior(ctx, goal)
	return out.String() + prior, err
}

func (e *Engine) checkPrior(ctx context.Context, goal string) (string, error) {
	runs, err := e.deps.Store.Runs(ctx, graph.TaskRef{GoalID: "theora-check", ID: "check"}, nil)
	if err != nil {
		return "", err
	}
	for _, run := range runs {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return "", err
		}
		for _, event := range events {
			var link struct {
				FixGoal string `json:"fix_goal"`
			}
			if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &link) != nil || link.FixGoal != goal {
				continue
			}
			var result checkResult
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return "", err
			}
			original, err := e.deps.Store.Goal(ctx, result.Goal)
			if err != nil {
				return "", err
			}
			var failures []agent.CheckItem
			for _, item := range result.Items {
				if item.Result == "fail" {
					failures = append(failures, item)
				}
			}
			data, err := json.Marshal(failures)
			return fmt.Sprintf("\n# Original design\n%s\n\n# Previous failed items\n%s\n", original.Design, data), err
		}
	}
	return "", nil
}

func (e *Engine) checkEvidence(goal string, run int64) string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "evidence", goal, fmt.Sprintf("check-%d", run))
}

func (e *Engine) writeCheckReport(run int64, result checkResult) error {
	dir := e.checkEvidence(result.Goal, run)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# Landing check: %s\n\n| 항목 | 판정 | 이유 | 증거 |\n| --- | --- | --- | --- |\n", result.Goal)
	escape := strings.NewReplacer("|", "\\|", "\r", "", "\n", "<br>")
	for _, item := range result.Items {
		fmt.Fprintf(&out, "| %s | %s | %s | %s |\n", escape.Replace(item.Item), item.Result, escape.Replace(item.Reason), escape.Replace(strings.Join(item.Evidence, ", ")))
	}
	return os.WriteFile(filepath.Join(dir, "report.md"), []byte(out.String()), 0644)
}

// The agent passes raw look paths; this callback enforces both the file and evidence boundaries.
func (e *Engine) checkLook(tree, dir, origin, temp string) (func(context.Context, agent.LookRequest) (string, codex.Image, error), func([]agent.CheckItem) error) {
	seen := map[string]codex.Image{}
	look := func(ctx context.Context, args agent.LookRequest) (string, codex.Image, error) {
		if args.Evidence != "" {
			image, ok := seen[args.Evidence]
			if !ok {
				return "", codex.Image{}, errors.New("unknown look evidence name")
			}
			return args.Evidence, image, nil
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", codex.Image{}, err
		}
		var data codex.Image
		var err error
		if args.URL != "" {
			name := filepath.Join(dir, fmt.Sprintf("look-%d.png", len(seen)+1))
			data, err = e.checkCapture(ctx, origin, name, args)
		} else {
			base, path := tree, args.Path
			if path == "{tmp}" || strings.HasPrefix(path, "{tmp}/") {
				if temp == "" {
					return "", data, errors.New("run temp directory is unavailable")
				}
				base, path = temp, strings.TrimPrefix(strings.TrimPrefix(path, "{tmp}"), "/")
			}
			data, err = checkPathImage(base, path)
		}
		if err != nil {
			return "", data, err
		}
		ext := ".png"
		if data.Mime == "image/jpeg" {
			ext = ".jpg"
		}
		name := fmt.Sprintf("look-%d%s", len(seen)+1, ext)
		if err := os.WriteFile(filepath.Join(dir, name), data.Data, 0644); err != nil {
			return "", data, err
		}
		seen[name] = data
		return name, data, nil
	}
	validate := func(items []agent.CheckItem) error {
		for _, item := range items {
			for _, name := range item.Evidence {
				if _, ok := seen[name]; !ok {
					return fmt.Errorf("unknown look evidence %q", name)
				}
			}
		}
		return nil
	}
	return look, validate
}

func (e *Engine) checkCapture(ctx context.Context, origin, path string, args agent.LookRequest) (codex.Image, error) {
	if !checkSameOrigin(origin, args.URL) {
		return codex.Image{}, errors.New("look URL must have the serve origin")
	}
	if e.deps.Screenshot == nil {
		return codex.Image{}, errors.New("browser capture is unavailable")
	}
	width, height := args.Width, args.Height
	if width == 0 {
		width = 1440
	}
	if height == 0 {
		height = 900
	}
	if width < 1 || height < 1 || width > 2000 || height > 2000 {
		return codex.Image{}, errors.New("capture dimensions must be 1–2000 pixels")
	}
	if err := e.deps.Screenshot(ctx, args.URL, path, width, height); err != nil {
		return codex.Image{}, err
	}
	return checkPathImage(filepath.Dir(path), filepath.Base(path))
}

func checkSameOrigin(origin, target string) bool {
	a, err := url.Parse(origin)
	if err != nil {
		return false
	}
	b, err := url.Parse(target)
	if err != nil || a.User != nil || b.User != nil || (a.Scheme != "http" && a.Scheme != "https") || a.Hostname() == "" {
		return false
	}
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func checkPathSyntax(path string) error {
	path = strings.ReplaceAll(path, "\\", "/")
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, ":") {
		return errors.New("look path must be relative")
	}
	for _, part := range strings.Split(path, "/") {
		clean := strings.ToLower(strings.TrimRight(part, " ."))
		if part == ".." || clean == ".git" || clean == ".theora" {
			return errors.New("look path crosses a reserved boundary")
		}
	}
	return nil
}

func checkPathImage(base, path string) (codex.Image, error) {
	if err := checkPathSyntax(path); err != nil {
		return codex.Image{}, err
	}
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		return codex.Image{}, err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return codex.Image{}, err
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(strings.ReplaceAll(path, "\\", "/"))))
	if err != nil {
		return codex.Image{}, err
	}
	rel, err := filepath.Rel(base, resolved)
	if err != nil {
		return codex.Image{}, err
	}
	if err := checkPathSyntax(filepath.ToSlash(rel)); err != nil {
		return codex.Image{}, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return codex.Image{}, err
	}
	defer root.Close()
	info, err := root.Stat(rel)
	if err != nil {
		return codex.Image{}, err
	}
	if !info.Mode().IsRegular() {
		return codex.Image{}, errors.New("look image is not a regular file")
	}
	file, err := root.Open(rel)
	if err != nil {
		return codex.Image{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, 5*1024*1024+1))
	err = errors.Join(err, file.Close())
	if err != nil {
		return codex.Image{}, err
	}
	return checkImage(data, filepath.Ext(path))
}

func checkImage(data []byte, ext string) (codex.Image, error) {
	mime := "image/png"
	if strings.EqualFold(ext, ".jpg") || strings.EqualFold(ext, ".jpeg") {
		mime = "image/jpeg"
	} else if !strings.EqualFold(ext, ".png") {
		return codex.Image{}, errors.New("look requires PNG or JPEG")
	}
	if len(data) > 5*1024*1024 || http.DetectContentType(data) != mime {
		return codex.Image{}, errors.New("look image exceeds 5 MiB or MIME does not match")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return codex.Image{}, err
	}
	if cfg.Width > 2000 || cfg.Height > 2000 {
		return codex.Image{}, errors.New("look image dimensions exceed 2000 pixels")
	}
	return codex.Image{Mime: mime, Data: data}, nil
}
