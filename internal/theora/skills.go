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
	list := map[string]any{"skills": skills, "plugins": plugins, "size": utf8.RuneCountInString(conversation.SkillText(a.home))}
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

// installSkill copies a skill or plugin from a folder on this computer or from a Git address into the home.
// Path picks a folder inside the source. The source is never changed.
func (a *consoleAPI) installSkill(r *http.Request) (any, error) {
	var body struct {
		Source string `json:"source"`
		Path   string `json:"path,omitempty"`
	}
	if err := decode(r, &body, 1<<16); err != nil {
		return nil, err
	}
	body.Source, body.Path = strings.TrimSpace(body.Source), strings.Trim(filepath.ToSlash(strings.TrimSpace(body.Path)), "/")
	if body.Source == "" {
		return nil, &apiError{400, lang.Errorf("폴더 경로나 Git 주소를 넣으세요")}
	}
	if body.Path != "" && !filepath.IsLocal(filepath.FromSlash(body.Path)) {
		return nil, &apiError{400, lang.Errorf("하위 폴더는 원본 안의 상대 경로여야 함: %s", body.Path)}
	}
	stage := filepath.Join(a.home, config.SkillInstalls, rand.Text())
	if err := os.MkdirAll(stage, 0700); err != nil {
		return nil, err
	}
	result, err := a.installFrom(r.Context(), stage, body.Source, filepath.FromSlash(body.Path))
	if cleanErr := fileio.RemoveAll(stage); cleanErr != nil {
		err = errors.Join(err, lang.Errorf("설치 임시 폴더를 지우지 못함 (%s): %w", stage, cleanErr))
	}
	if result.Name != "" {
		a.settingsChanged()
	}
	return result, err
}

func (a *consoleAPI) installFrom(ctx context.Context, stage, source, sub string) (installed, error) {
	src, fallback, err := a.resolveSource(ctx, stage, source)
	if err != nil {
		return installed{}, err
	}
	if sub != "" {
		src, fallback = filepath.Join(src, sub), filepath.Base(sub)
	}
	kind, name, err := readSource(src, fallback)
	if err != nil {
		return installed{}, &apiError{400, err}
	}
	copied := filepath.Join(stage, "copy")
	skipped, err := copyTree(src, copied)
	if err != nil {
		return installed{}, err
	}
	a.skillsMu.Lock()
	defer a.skillsMu.Unlock()
	parent := kind.Dir(a.home)
	entries, err := config.ReadOptionalDir(parent)
	if err != nil {
		return installed{}, err
	}
	if existing := taken(entries, name); existing != "" {
		return installed{}, &apiError{409, lang.Errorf("이미 설치됨 · %s", existing)}
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return installed{}, err
	}
	if err := fileio.Rename(copied, filepath.Join(parent, name)); err != nil {
		return installed{}, err
	}
	return installed{Kind: kind, Name: name, Skipped: skipped}, clientError(config.SetTurnedOn(a.home, kind, name, true))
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
