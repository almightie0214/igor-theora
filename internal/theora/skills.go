package theora

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (a *consoleAPI) listSkills(*http.Request) (any, error) {
	type skillRow struct {
		config.InstalledSkill
		Error string `json:"error,omitempty"`
	}
	type pluginRow struct {
		config.Plugin
		Unused []string `json:"unused,omitempty"`
		Error  string   `json:"error,omitempty"`
	}
	l := a.language()
	installedSkills, installedPlugins, err := config.LoadSkills(a.home)
	skills, plugins := []skillRow{}, []pluginRow{}
	for _, s := range installedSkills {
		skills = append(skills, skillRow{s, l.Error(s.Err)})
	}
	for _, p := range installedPlugins {
		row := pluginRow{Plugin: p, Error: l.Error(p.Err)}
		for _, part := range p.Unused {
			row.Unused = append(row.Unused, l.Error(part))
		}
		plugins = append(plugins, row)
	}
	// The size is how many characters a new conversation gets of them.
	list := map[string]any{"skills": skills, "plugins": plugins, "size": utf8.RuneCountInString(conversation.SkillText(a.home)),
		"dir": config.SkillKind.Dir(a.home), "ready": config.ReadySkills()}
	if err != nil {
		list["error"] = l.Error(err)
	}
	return list, nil
}

type installed struct {
	Kind    config.ItemKind `json:"kind"`
	Name    string          `json:"name"`
	Skipped []string        `json:"skipped,omitempty"`
}

func (a *consoleAPI) skillRoutes(mux *http.ServeMux) {
	for path, fn := range map[string]endpoint{
		"GET /api/skills":              a.listSkills,
		"POST /api/skills":             a.whenReady(a.installSkill),
		"POST /api/skills/look":        a.whenReady(a.lookAtSkill),
		"DELETE /api/skills/look/{id}": a.dropLook,
		"GET /api/skills/external":     a.externalSkills,
		"GET /api/skills/{name}/text":  a.itemTexts(config.SkillKind),
		"DELETE /api/skills/{name}":    a.deleteItem(config.SkillKind),
		"PUT /api/skills/{name}":       a.toggleItem(config.SkillKind),
		"GET /api/plugins/{name}/text": a.itemTexts(config.PluginKind),
		"DELETE /api/plugins/{name}":   a.deleteItem(config.PluginKind),
		"PUT /api/plugins/{name}":      a.toggleItem(config.PluginKind),
	} {
		mux.HandleFunc(path, a.jsonHandler(fn))
	}
}

// installSkill copies a skill or plugin into the home: from a folder on this computer or a Git address, from what the
// person looked at before, or from those that come with Theora. The source is never changed.
func (a *consoleAPI) installSkill(r *http.Request) (any, error) {
	var body struct {
		skillSource
		Look  string `json:"look,omitempty"`
		Ready string `json:"ready,omitempty"`
	}
	if err := decode(r, &body, 1<<16); err != nil {
		return nil, err
	}
	stage, err := a.stage(cmp.Or(body.Look, rand.Text()))
	if err != nil {
		return nil, err
	}
	var skipped []string
	switch {
	case body.Look != "":
	case slices.Contains(config.ReadySkills(), body.Ready):
		err = config.CopyReadySkill(body.Ready, filepath.Join(stage, "copy", body.Ready))
	default:
		skipped, err = a.fetch(r.Context(), stage, body.skillSource)
	}
	result := installed{Skipped: skipped}
	if err == nil {
		err = a.installStaged(stage, &result)
	}
	if body.Look == "" || err == nil { // The window of a look that could not be installed is still open.
		err = errors.Join(err, dropStage(stage))
	}
	if result.Name != "" {
		a.settingsChanged()
	}
	return result, err
}

// skillSource is a folder on this computer or a Git address. Path picks a folder inside it.
type skillSource struct {
	Source string `json:"source"`
	Path   string `json:"path,omitempty"`
}

// stage is the folder in which one that is being installed waits, under copy and its name.
func (a *consoleAPI) stage(id string) (string, error) {
	if err := config.ValidItemName(id); err != nil {
		return "", &apiError{400, err}
	}
	return filepath.Join(a.home, config.SkillInstalls, id), nil
}

func dropStage(stage string) error {
	if err := fileio.RemoveAll(stage); err != nil {
		return lang.Errorf("설치 임시 폴더를 지우지 못함 (%s): %w", stage, err)
	}
	return nil
}

// fetch copies the source into the stage and tells which links it left out.
func (a *consoleAPI) fetch(ctx context.Context, stage string, from skillSource) ([]string, error) {
	source, sub := strings.TrimSpace(from.Source), filepath.FromSlash(strings.Trim(filepath.ToSlash(strings.TrimSpace(from.Path)), "/"))
	if source == "" {
		return nil, &apiError{400, lang.Errorf("폴더 경로나 Git 주소를 넣으세요")}
	}
	if sub != "" && !filepath.IsLocal(sub) {
		return nil, &apiError{400, lang.Errorf("하위 폴더는 원본 안의 상대 경로여야 함: %s", from.Path)}
	}
	if err := os.MkdirAll(stage, 0700); err != nil {
		return nil, err
	}
	src, fallback, err := a.resolveSource(ctx, stage, source)
	if err != nil {
		return nil, err
	}
	if sub != "" {
		src, fallback = filepath.Join(src, sub), filepath.Base(sub)
	}
	_, name, err := readSource(src, fallback)
	if err != nil {
		return nil, &apiError{400, err}
	}
	return copyTree(src, filepath.Join(stage, "copy", name))
}

// staged finds what waits in a stage.
func staged(stage string) (dir string, kind config.ItemKind, name string, err error) {
	names, err := config.ReadOptionalDir(filepath.Join(stage, "copy"))
	if err != nil {
		return "", "", "", err
	}
	if len(names) != 1 {
		return "", "", "", &apiError{404, lang.Errorf("살펴본 것이 남아 있지 않습니다. 다시 살펴보세요")}
	}
	dir = filepath.Join(stage, "copy", names[0].Name())
	kind, name, err = readSource(dir, names[0].Name())
	if err != nil {
		err = &apiError{400, err}
	}
	return dir, kind, name, err
}

func (a *consoleAPI) installStaged(stage string, result *installed) error {
	dir, kind, name, err := staged(stage)
	if err != nil {
		return err
	}
	a.skillsMu.Lock()
	defer a.skillsMu.Unlock()
	parent := kind.Dir(a.home)
	entries, err := config.ReadOptionalDir(parent)
	if err != nil {
		return err
	}
	if existing := taken(entries, name); existing != "" {
		return &apiError{409, lang.Errorf("이미 설치됨 · %s", existing)}
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	if err := fileio.Rename(dir, filepath.Join(parent, name)); err != nil {
		return err
	}
	result.Kind, result.Name = kind, name
	return clientError(config.SetTurnedOn(a.home, kind, name, true))
}

// resolveSource finds the folder to install: a local folder as it is, otherwise a shallow clone of the Git address.
// fallback names the skill when its own files give no name.
func (a *consoleAPI) resolveSource(ctx context.Context, stage, source string) (string, string, error) {
	if filepath.IsAbs(source) {
		real, err := filepath.EvalSymlinks(source)
		if err != nil {
			return "", "", &apiError{400, lang.Errorf("폴더를 열 수 없음: %w", err)}
		}
		if err := a.outsideSecrets(real); err != nil {
			return "", "", err
		}
		return real, filepath.Base(source), nil
	}
	if strings.HasPrefix(source, "-") || !strings.Contains(source, "://") && !strings.Contains(source, "@") {
		return "", "", &apiError{400, lang.Errorf("절대 경로의 폴더나 Git 주소(https://…, git@…)를 넣으세요: %s", source)}
	}
	cmd, err := gitops.ProjectCommand(ctx, stage, "-c", "protocol.ext.allow=never", "clone", "--depth", "1", "--quiet", "--", source, "repo")
	if err != nil {
		return "", "", err
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", "", &apiError{400, gitops.CommandError(cmd.Args[1:], err, out)}
		}
		return "", "", err
	}
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(filepath.ToSlash(source), "/")), ".git")
	if _, after, ok := strings.Cut(name, ":"); ok {
		name = after
	}
	return filepath.Join(stage, "repo"), name, nil
}

// outsideSecrets refuses a source that holds credentials, which the model could then read in the home.
func (a *consoleAPI) outsideSecrets(path string) error {
	secrets, err := config.SecretsDir(a.profile)
	if err != nil {
		return err
	}
	for _, protected := range append([]string{secrets}, prefixed(a.profile, config.ProfileSecrets)...) {
		if rel, err := filepath.Rel(protected, path); err == nil && (rel == "." || filepath.IsLocal(rel)) ||
			strings.HasPrefix(strings.ToLower(protected), strings.ToLower(path)+string(filepath.Separator)) {
			return &apiError{400, lang.Errorf("비밀 경로를 담은 폴더는 설치할 수 없음: %s", path)}
		}
	}
	return nil
}

func prefixed(profile string, names []string) []string {
	var paths []string
	for _, name := range names {
		paths = append(paths, filepath.Join(profile, filepath.FromSlash(name)))
	}
	return paths
}

// readSource tells a skill from a plugin and finds the name it installs under.
func readSource(src, fallback string) (kind config.ItemKind, name string, err error) {
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return "", "", lang.Errorf("폴더가 아님: %s", src)
	}
	if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err == nil {
		s, err := config.ReadSkill(src)
		if err != nil {
			return "", "", err
		}
		return config.SkillKind, cmp.Or(s.Name, fallback), config.ValidItemName(cmp.Or(s.Name, fallback))
	}
	if !config.IsPlugin(src) {
		return "", "", lang.Errorf("SKILL.md도 플러그인(plugin.json이나 skills/)도 없음")
	}
	p, err := config.ReadPlugin(src)
	if !p.Usable() {
		return "", "", err
	}
	return config.PluginKind, cmp.Or(p.Name, fallback), config.ValidItemName(cmp.Or(p.Name, fallback))
}

// taken returns the conflicting name, ignoring case because Windows does.
func taken(entries []os.DirEntry, name string) string {
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) {
			return e.Name()
		}
	}
	return ""
}

// copyTree copies regular files and folders. Links are not followed and Git folders are left out;
// the links it skips are returned so the person sees them.
func copyTree(src, dst string) ([]string, error) {
	var skipped []string
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir() && d.Name() == ".git" && rel != ".":
			return filepath.SkipDir
		case d.IsDir():
			return os.MkdirAll(target, 0700)
		case !d.Type().IsRegular():
			skipped = append(skipped, filepath.ToSlash(rel))
			return nil
		}
		return copyFile(path, target)
	})
	return skipped, err
}

func copyFile(src, dst string) error {
	in, info, err := fileio.OpenRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()&0700|0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// itemFolder validates the requested name and checks its folder under skillsMu.
func (a *consoleAPI) itemFolder(kind config.ItemKind, name string) (string, error) {
	if err := config.ValidItemName(name); err != nil {
		return "", &apiError{400, err}
	}
	dir := filepath.Join(kind.Dir(a.home), name)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", &apiError{404, lang.Errorf("설치되지 않음 · %s", name)}
	}
	return dir, nil
}

// deleteItem removes the folder before clearing its switch.
func (a *consoleAPI) deleteItem(kind config.ItemKind) endpoint {
	return func(r *http.Request) (any, error) {
		name := r.PathValue("name")
		a.skillsMu.Lock()
		defer a.skillsMu.Unlock()
		dir, err := a.itemFolder(kind, name)
		if err != nil {
			return nil, err
		}
		if err := fileio.RemoveAll(dir); err != nil {
			return nil, lang.Errorf("지우지 못함 (%s): %w", dir, err)
		}
		err = config.SetTurnedOn(a.home, kind, name, false)
		a.settingsChanged()
		return okResult(err)
	}
}

// toggleItem changes an installed item for conversations started afterwards.
func (a *consoleAPI) toggleItem(kind config.ItemKind) endpoint {
	return func(r *http.Request) (any, error) {
		var body struct {
			On bool `json:"on"`
		}
		if err := decode(r, &body, 1<<10); err != nil {
			return nil, err
		}
		name := r.PathValue("name")
		a.skillsMu.Lock()
		defer a.skillsMu.Unlock()
		if _, err := a.itemFolder(kind, name); err != nil {
			return nil, err
		}
		if err := config.SetTurnedOn(a.home, kind, name, body.On); err != nil {
			return okResult(err)
		}
		a.settingsChanged()
		return okResult(nil)
	}
}
