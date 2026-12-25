package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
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
	common   string // the Git folder that its checkouts share
	settings []string
	hooks    string
	lent     string // the file that names the object stores it borrows from
	// linked tells that a file or a link that a model may have made leads to one of these.
	linked bool
}

type places struct {
	repo string
	// folder is the Git folder that receives a push, which Git is told of instead of looking for it.
	folder string
	// work is the checkout that Git is told of, whatever the repository names.
	work string
	// strange tells that a model may have chosen this repository, so that nothing in it counts as the person's.
	strange bool
	// theirs tells that a model could have written a setting, once these were looked at.
	theirs bool
	// unread is why not all of this is known. A command that only reads goes on with what is.
	unread error
	kept   keptFiles
	all    []place
	top    string // the checkout that Git takes, going no further up
}

// findPlaces lists the checkouts from a folder up. Git may turn down one that a model made, so all count.
func findPlaces(repo string) (*places, error) {
	dir, err := realPath(repo)
	if err != nil {
		return nil, err
	}
	kept, err := written()
	p := &places{repo: repo, kept: kept, unread: err}
	for ; ; dir = filepath.Dir(dir) {
		found := place{top: dir}
		folder, err := kept.gitFolder(&found, dir, ".git")
		if err == nil {
			err = kept.read(&found, folder)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			p.unread = errors.Join(p.unread, err)
		}
		if found.common != "" {
			p.all = append(p.all, found)
			if _, err := os.Stat(filepath.Join(folder, "HEAD")); err == nil && p.top == "" {
				p.top = dir
			}
		}
		if filepath.Dir(dir) == dir {
			return p, nil
		}
	}
}

// placesOf is findPlaces for a Git folder itself. found tells of the way that led there.
func placesOf(found place, folder string) (*places, error) {
	to, err := findPlaces(folder)
	if err != nil {
		return nil, err
	}
	to.unread = errors.Join(to.unread, to.kept.read(&found, folder))
	found.top = folder
	to.folder, to.all = folder, append([]place{found}, to.all...)
	return to, nil
}

// realPath gives the physical path under the one name that the disk itself has for it, whatever drive or share led there.
func realPath(path string) (string, error) {
	path, err := PhysicalPath(path)
	if err != nil {
		return "", err
	}
	if disk, _ := diskPath(path); disk != "" {
		path = disk
	}
	return path, nil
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
	path := strings.TrimPrefix(strings.TrimRight(string(text), "\r\n"), "gitdir: ")
	if !k.own(file) {
		if fileio.Remote(dir, path) {
			return "", leadsAway(file, path)
		}
		found.linked = true
	}
	return k.follow(found, dir, path)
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
	found.common = common
	var errs []error
	look := func(dir, name string) string {
		file, err := k.follow(found, dir, name)
		if !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
		return file
	}
	for _, name := range [][2]string{{common, "config"}, {common, "config.worktree"}, {folder, "config.worktree"}} {
		if file := look(name[0], name[1]); file != "" {
			found.settings = append(found.settings, file)
		}
	}
	found.hooks, found.lent = look(common, "hooks"), look(common, "objects/info/alternates")
	return errors.Join(errs...)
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
			return realPath(dir)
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
		if dir, err = realPath(dir); err != nil {
			return "", err
		}
		if !k.own(filepath.Join(dir, part)) {
			if fileio.Remote(dir, to) {
				return "", leadsAway(filepath.Join(dir, part), to)
			}
			found.linked = true
		}
		name = to + string(filepath.Separator) + strings.TrimLeftFunc(name, separator)
	}
}

// own tells whether a file or hooks folder, by its physical path, is one that no model could have written. In a
// checkout that is only what its Git folder holds for Git: the rest came there with commits, tools and Tasks too.
func (p *places) own(file string) bool {
	if p.strange {
		return false
	}
	for _, found := range p.all {
		if slices.Contains(found.settings, file) || file == found.hooks || file == found.lent {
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
	dir, err = realPath(strings.TrimSuffix(out, "\n"))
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
	if p.work != "" {
		options = append(options, "--work-tree="+p.work)
	}
	cmd, err := projectCommand(ctx, p.repo, append(options, args...)...)
	if err != nil {
		return "", err
	}
	cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1") // It is not known yet who named the address.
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

// written adds to these the home, where only Theora and the models of its Tasks write. With an error it takes models to have
// written everywhere.
func written() (keptFiles, error) {
	kept, err := readKept()
	if err != nil {
		return keptFiles{"": nil}, err
	}
	home, err := config.HomeDir()
	if err != nil {
		return keptFiles{"": nil}, err
	}
	if home, err = realPath(home); err == nil {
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
		folder, _ = diskName(folder)
		before, known := kept[folder]
		now := []string{}
		for _, file := range files {
			file, _ = diskName(file)
			if within(folder, file) && !slices.Contains(now, file) && (!known || slices.Contains(before, file)) {
				now = append(now, file)
			}
		}
		kept[folder] = now
	}
	return kept.write()
}

// Renamed carries what is known of a folder that a model could write over to its new name. The caller of OpenToModel calls
// it too, and lets nobody else in between.
func Renamed(from, to string) error {
	kept, err := readKept()
	if err != nil {
		return err
	}
	from, _ = diskName(from)
	to, _ = diskName(to)
	moved := func(name string) string {
		if rel, err := filepath.Rel(from, name); err == nil && filepath.IsLocal(rel) {
			return filepath.Join(to, rel)
		}
		return name
	}
	now := keptFiles{}
	for folder, files := range kept {
		files = slices.Clone(files)
		for i := range files {
			files[i] = moved(files[i])
		}
		now[moved(folder)] = files
	}
	return now.write()
}

func (k keptFiles) write() error {
	path, err := keptPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

// diskName gives the name that these have for a file, and false when a model may have written the same file under another.
func diskName(file string) (string, bool) {
	dir, one := diskPath(filepath.Dir(file))
	if dir == "" {
		dir = filepath.Dir(file)
	}
	return fileio.NormalizedPath(filepath.Join(dir, filepath.Base(file))), one
}

func (k keptFiles) own(file string) bool {
	name, one := diskName(file)
	if !one {
		return k.somewhere(file)
	}
	for folder, files := range k {
		if within(folder, name) && !slices.Contains(files, name) {
			return false
		}
	}
	return true
}

func (k keptFiles) somewhere(file string) bool {
	name, _ := diskName(file)
	for _, files := range k {
		if slices.Contains(files, name) {
			return true
		}
	}
	return false
}

func within(folder, file string) bool {
	rel, err := filepath.Rel(folder, file)
	return folder == "" || err == nil && filepath.IsLocal(rel)
}
