package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// place is one checkout Git may find for a folder, and what Git reads for it, by its physical path.
type place struct {
	top      string
	settings []string
	hooks    string
	// linked tells that a file or a link that a model may have made leads to one of these.
	linked bool
}

type places struct {
	repo string
	// folder is the Git folder that receives a push, which Git is told of instead of looking for it.
	folder string
	kept   keptFiles
	all    []place
	top    string // the checkout that Git takes, going no further up
}

// findPlaces lists the checkouts from a folder up. Git may turn down one that a model made, so all count.
func findPlaces(repo string) (*places, error) {
	kept, err := written()
	if err != nil {
		return nil, err
	}
	dir, err := PhysicalPath(repo)
	if err != nil {
		return nil, err
	}
	p := &places{repo: repo, kept: kept}
	for ; ; dir = filepath.Dir(dir) {
		found := place{top: dir}
		folder, err := kept.gitFolder(&found, dir, ".git")
		if err == nil {
			err = kept.read(&found, folder)
		}
		if err == nil {
			p.all = append(p.all, found)
			if _, err := os.Stat(filepath.Join(folder, "HEAD")); err == nil && p.top == "" {
				p.top = dir
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if filepath.Dir(dir) == dir {
			return p, nil
		}
	}
}

// localAddress gives the path of an address that Git serves on this PC itself.
func localAddress(repo, address string) (path string, ok bool) {
	if path, ok = strings.CutPrefix(address, "file://"); ok {
		if plain, err := url.PathUnescape(path); err == nil {
			path = plain
		}
		if drive := strings.TrimPrefix(path, "/"); filepath.VolumeName(drive) != "" {
			path = drive
		}
		return path, true
	}
	if filepath.IsAbs(address) {
		return address, true
	}
	if host, _, remote := strings.Cut(address, ":"); address == "" || remote && !strings.Contains(host, "/") {
		return "", false
	}
	return filepath.Join(repo, address), true
}

// findReceiver finds the repository that a path names, trying what Git tries, and nil for none.
func findReceiver(path string) (*places, error) {
	kept, err := written()
	if err != nil {
		return nil, err
	}
	for _, end := range []string{"/.git", "", ".git/.git", ".git"} {
		found := place{}
		base, name := filepath.Split(filepath.Clean(path) + filepath.FromSlash(end))
		if base, err = kept.follow(&found, "", base); err != nil {
			continue
		}
		folder, err := kept.gitFolder(&found, base, name)
		if err != nil {
			continue
		}
		if _, err = os.Stat(filepath.Join(folder, "HEAD")); err != nil {
			continue
		}
		if err = kept.read(&found, folder); err != nil {
			return nil, err
		}
		p, err := findPlaces(folder)
		if err != nil {
			return nil, err
		}
		found.top = folder
		p.folder, p.all = folder, append([]place{found}, p.all...)
		return p, nil
	}
	return nil, nil
}

// gitFolder finds the Git folder by a name in a folder: the one there, or the one that a file there names.
func (k keptFiles) gitFolder(found *place, dir, name string) (string, error) {
	path, err := k.follow(found, dir, name)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return path, err
	}
	return k.named(found, dir, path)
}

// named goes to the folder that a .git or commondir file names, relative to dir.
func (k keptFiles) named(found *place, dir, file string) (string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	if !k.own(file) {
		found.linked = true
	}
	return k.follow(found, dir, strings.TrimPrefix(strings.TrimRight(string(text), "\r\n"), "gitdir: "))
}

// read finds the files that Git reads for a Git folder.
func (k keptFiles) read(found *place, folder string) error {
	common := folder
	file, err := k.follow(found, folder, "commondir")
	if err == nil {
		if common, err = k.named(found, folder, file); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, name := range [][2]string{{common, "config"}, {common, "config.worktree"}, {folder, "config.worktree"}} {
		if file, err = k.follow(found, name[0], name[1]); err == nil {
			found.settings = append(found.settings, file)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if found.hooks, err = k.follow(found, common, "hooks"); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return err
}

// follow gives the physical path of a name in a folder, going over its links one by one as Git does, and marks the place
// when a model may have made one of them.
func (k keptFiles) follow(found *place, dir, name string) (string, error) {
	separator := func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) }
	for links := 0; ; {
		if volume := filepath.VolumeName(name); volume != "" {
			dir, name = volume+string(filepath.Separator), name[len(volume):]
		} else if name != "" && os.IsPathSeparator(name[0]) {
			dir = filepath.VolumeName(dir) + string(filepath.Separator)
		}
		name = strings.TrimLeftFunc(name, separator)
		if name == "" {
			return PhysicalPath(dir)
		}
		part := name
		if end := strings.IndexFunc(name, separator); end >= 0 {
			part = name[:end]
		}
		name = name[len(part):]
		if part == ".." {
			dir = filepath.Dir(dir)
			name = strings.TrimLeftFunc(name, separator)
			continue
		}
		to, err := os.Readlink(filepath.Join(dir, part))
		if err != nil { // Not a link.
			dir = filepath.Join(dir, part)
			name = strings.TrimLeftFunc(name, separator)
			continue
		}
		if links++; links > 40 {
			return "", lang.Errorf("링크가 끝없이 이어짐: %s", filepath.Join(dir, part))
		}
		if dir, err = PhysicalPath(dir); err != nil {
			return "", err
		}
		if !k.own(filepath.Join(dir, part)) {
			found.linked = true
		}
		name = to + string(filepath.Separator) + strings.TrimLeftFunc(name, separator)
	}
}

// own tells whether a file or hooks folder, by its physical path, is one that no model could have written. In a
// checkout that is only what its Git folder holds for Git: the rest came there with commits, tools and Tasks too.
func (p *places) own(file string) bool {
	for _, found := range p.all {
		if slices.Contains(found.settings, file) || file == found.hooks {
			// Behind a link that a model may have turned, only what the sandbox kept from it will do.
			return p.kept.own(file) && (!found.linked || p.kept.somewhere(file))
		}
	}
	for _, found := range p.all {
		if within(found.top, file) {
			return false
		}
		if found.top == p.top {
			break
		}
	}
	return p.kept.own(file)
}

// setting is one that a repository gives, by its name as Git prints it. own tells that no model could have written it.
type setting struct {
	key, value, file string
	own              bool
}

// personal tells whether Git may follow the setting only when the person made it.
func (s setting) personal() bool {
	if s.key == "core.fsmonitor" && (s.value == "true" || s.value == "false") {
		return false
	}
	return programKey.MatchString(s.key) || routeKey.MatchString(s.key) || s.key == "core.worktree"
}

// list reads the settings of the repository itself, in the order that Git takes them.
func (p *places) list(ctx context.Context) ([]setting, error) {
	out, err := p.git(ctx, "config", "--list", "-z", "--show-scope", "--show-origin")
	if err != nil {
		return nil, err
	}
	var settings []setting
	fields := strings.Split(out, "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		if fields[i] != "local" && fields[i] != "worktree" {
			continue
		}
		s := setting{file: strings.TrimPrefix(fields[i+1], "file:")}
		s.key, s.value, _ = strings.Cut(fields[i+2], "\n")
		if !filepath.IsAbs(s.file) {
			s.file = filepath.Join(p.top, s.file)
		}
		var way place
		physical, err := p.kept.follow(&way, "", s.file)
		s.own = err == nil && !way.linked && p.own(physical)
		settings = append(settings, s)
	}
	return settings, nil
}

// hooks finds the folder Git takes the repository's hooks from and whether no model could have written it, nor the setting
// that names it. Git names it, as the person's own settings may move it.
func (p *places) hooks(ctx context.Context) (dir string, own bool) {
	if len(p.all) == 0 {
		return "", false
	}
	out, err := p.git(ctx, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return "", false // The command that asks fails on this repository too, and says why.
	}
	dir, err = PhysicalPath(strings.TrimSpace(out))
	if err != nil || !p.own(dir) {
		return dir, false
	}
	if slices.ContainsFunc(p.all, func(found place) bool { return found.hooks == dir }) {
		return dir, true
	}
	settings, err := p.list(ctx)
	return dir, err == nil && !slices.ContainsFunc(settings, func(s setting) bool { return s.key == "core.hookspath" && !s.own })
}

func (p *places) git(ctx context.Context, args ...string) (string, error) {
	options := []string{"-c", "safe.bareRepository=explicit"}
	if p.folder != "" {
		options = append(options, "--git-dir="+p.folder)
	}
	cmd, err := projectCommand(ctx, p.repo, append(options, args...)...)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = CommandError(args, err, exit.Stderr)
	}
	return string(out), err
}

// keptFiles are, for each folder that a sandbox let a model write, the Git files in it that every such sandbox kept
// from the model.
type keptFiles map[string][]string

func keptPath() (string, error) {
	home, err := config.HomeDir()
	return filepath.Join(home, "data", "sandbox-folders.json"), err
}

func readKept() (kept keptFiles, err error) {
	path, err := keptPath()
	if err != nil {
		return nil, err
	}
	if _, err = fileio.ReadJSON(path, &kept, true); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return kept, err
}

// written adds to these the home, where only Theora and the models of its Tasks write.
func written() (keptFiles, error) {
	kept, err := readKept()
	if err != nil {
		return nil, err
	}
	home, err := config.HomeDir()
	if err != nil {
		return nil, err
	}
	if home, err = PhysicalPath(home); err == nil {
		if kept == nil {
			kept = keptFiles{}
		}
		kept[fileio.NormalizedPath(home)] = nil
	}
	return kept, nil
}

// OpenToModel records, before a sandbox starts, the folders it lets a model write and the Git files that it keeps from
// the model. Folders that are gone leave the record. One caller at a time writes it.
func OpenToModel(folders []string, files []string) error {
	kept, err := readKept()
	if err != nil {
		return err
	}
	if kept == nil {
		kept = keptFiles{}
	}
	for folder := range kept {
		if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
			delete(kept, folder)
		}
	}
	for _, folder := range folders {
		folder = fileio.NormalizedPath(folder)
		before, known := kept[folder]
		now := []string{}
		for _, file := range files {
			file = fileio.NormalizedPath(file)
			if within(folder, file) && !slices.Contains(now, file) && (!known || slices.Contains(before, file)) {
				now = append(now, file)
			}
		}
		kept[folder] = now
	}
	path, err := keptPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

func (k keptFiles) own(file string) bool {
	file = fileio.NormalizedPath(file)
	for folder, files := range k {
		if within(folder, file) && !slices.Contains(files, file) {
			return false
		}
	}
	return true
}

func (k keptFiles) somewhere(file string) bool {
	file = fileio.NormalizedPath(file)
	for _, files := range k {
		if slices.Contains(files, file) {
			return true
		}
	}
	return false
}

func within(folder, file string) bool {
	rel, err := filepath.Rel(folder, file)
	return err == nil && filepath.IsLocal(rel)
}
