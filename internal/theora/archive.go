package theora

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// The paused run may depend on an unpublished generated gate or merged base.
// Save its reachable Git history, so resuming does not require the old checkout.
func (p archivePaths) addExport(ctx context.Context, t *tar.Writer, rel string) error {
	dir := filepath.Join(p.project, rel, "export")
	if err := plainDirectories(p.project, filepath.Join(dir, ".git")); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	bundle := filepath.Join(p.stage, "export.bundle")
	if err := archiveGit(ctx, dir, "bundle", "create", bundle, "--all", "HEAD"); err != nil {
		return err
	}
	if err := archiveGit(ctx, dir, "bundle", "verify", bundle); err != nil {
		return err
	}
	return tarFile(t, bundle, filepath.ToSlash(filepath.Join(rel, "export.bundle")))
}
func archiveGit(ctx context.Context, dir string, args ...string) error {
	exe, err := gitops.Executable()
	if err != nil {
		return err
	}
	cmd := gitops.Command(ctx, exe, append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "protocol.file.allow=always", "-c", gitops.LongPaths}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0"}
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return gitops.CommandError(args, err, out)
	}
	return nil
}

// resumable names an empty file beside the rows of a Task that can go on, for which its pack needs more.
const resumable = "resumable"

// shelve archives an item without its files, which stay where they are until compress packs them. That takes long, and the
// item can come back at once until then.
func (p archivePaths) shelve(db *store.Store, item store.ArchiveItem, left store.Left, automatic bool) error {
	if err := resetFolder(p.loose); err != nil {
		return err
	}
	err := db.ArchiveRows(item, left, automatic, func(rows io.WriterTo) error {
		if err := fileio.WriteFile(filepath.Join(p.loose, "project.key"), []byte(filepath.Base(p.project)), 0600); err != nil {
			return err
		}
		if p.isTask() {
			run, err := db.TaskRun(p.id)
			if err != nil {
				return err
			}
			if run != nil && run.Finished(p.id) == nil {
				if err := fileio.WriteFile(filepath.Join(p.loose, resumable), nil, 0600); err != nil {
					return err
				}
			}
		}
		return saveRows(filepath.Join(p.loose, "rows.jsonl"), rows)
	})
	if err != nil {
		state, readErr := db.ArchiveItem(p.id)
		if readErr == nil && state.ArchivedAt == "" {
			readErr = fileio.RemoveAll(p.loose)
		}
		return errors.Join(err, readErr)
	}
	return nil
}

// saveRows writes what the database will have no more, and reads it again from the file.
func saveRows(path string, rows io.WriterTo) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	written := sha256.New()
	_, err = rows.WriteTo(io.MultiWriter(f, written))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	_, err = rereads(path, written)
	return err
}

// compress packs what shelve left where it was, and removes that once the pack is known to hold it. It ends early with ctx,
// and the item stays as it was.
func (p archivePaths) compress(ctx context.Context, db *store.Store) (err error) {
	if err = p.readProject(filepath.Join(p.loose, "project.key")); err != nil {
		return err
	}
	dirs, err := p.sources()
	if err != nil {
		return err
	}
	if err = resetFolder(p.stage); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(p.stage)) }()
	if p.isTask() {
		if err = snapshot.BundleTask(ctx, filepath.Join(p.project, "internal.git"), p.id, filepath.Join(p.stage, "refs.bundle")); err != nil {
			return err
		}
	}
	digest, err := p.writePack(ctx, dirs)
	if err == nil {
		err = p.markCleanup()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = db.Packed(p.id, digest)
	}
	if err != nil {
		state, readErr := db.ArchiveItem(p.id)
		if readErr == nil && state.PackHash == "" {
			return errors.Join(err, removeFile(p.pack+".cleanup"), removeFile(p.pack))
		}
		return errors.Join(err, readErr)
	}
	return p.cleanup(context.WithoutCancel(ctx), true)
}

func resetFolder(dir string) error {
	if err := fileio.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0700)
}
func (p archivePaths) markCleanup() error {
	return fileio.WriteFile(p.pack+".cleanup", []byte(filepath.Base(p.project)), 0600)
}
func removeFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
func (p archivePaths) cleanup(ctx context.Context, deferPrune bool) error {
	if err := p.readProject(p.pack + ".cleanup"); err != nil {
		return err
	}
	if _, err := os.Stat(p.pack); err != nil {
		return err
	}
	if err := p.removeSources(ctx, deferPrune); err != nil {
		return err
	}
	return errors.Join(fileio.RemoveAll(p.loose), removeFile(p.pack+".cleanup"))
}

// removeSources removes what an item has outside of its archive.
func (p archivePaths) removeSources(ctx context.Context, deferPrune bool) error {
	dirs, err := p.sources()
	if err != nil {
		return err
	}
	for _, rel := range dirs {
		if err = fileio.RemoveAll(filepath.Join(p.project, rel)); err != nil {
			return err
		}
	}
	if p.isTask() {
		return snapshot.RemoveTaskRefs(ctx, filepath.Join(p.project, "internal.git"), p.id, deferPrune)
	}
	return nil
}

// clear removes what the archive of a live item left.
func (p archivePaths) clear() error {
	return errors.Join(removeFile(p.pack+".cleanup"), removeFile(p.pack), fileio.RemoveAll(p.loose))
}

// unshelve brings an item back that is not compressed yet: its files never went.
func (p archivePaths) unshelve(db *store.Store) error {
	rows, err := os.Open(filepath.Join(p.loose, "rows.jsonl"))
	if err != nil {
		return err
	}
	if err := errors.Join(db.RestoreRows(p.id, rows), rows.Close()); err != nil {
		return err
	}
	return p.clear()
}

func (p archivePaths) restore(ctx context.Context, db *store.Store, digest string) (err error) {
	if digest == "" {
		return p.unshelve(db)
	}
	if err = resetFolder(p.stage); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(p.stage)) }()
	verified, err := p.verified(digest)
	if err != nil {
		return err
	}
	if err = errors.Join(p.unpack(verified), verified.Close()); err != nil {
		return err
	}
	if err = p.readProject(filepath.Join(p.stage, "project.key")); err != nil {
		return err
	}
	rows, err := os.Open(filepath.Join(p.stage, "rows.jsonl"))
	if err != nil {
		return err
	}
	defer rows.Close()
	if err = p.markCleanup(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			state, readErr := db.ArchiveItem(p.id)
			if readErr == nil && state.ArchivedAt != "" {
				err = errors.Join(err, p.cleanup(context.WithoutCancel(ctx), false))
			}
			err = errors.Join(err, readErr)
		}
	}()
	if err = p.restoreFiles(ctx); err != nil {
		return err
	}
	bundle := filepath.Join(p.stage, "refs.bundle")
	if _, err = os.Stat(bundle); err == nil {
		if err = snapshot.RestoreTaskRefs(ctx, filepath.Join(p.project, "internal.git"), p.id, bundle); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = db.RestoreRows(p.id, rows); err != nil {
		return err
	}
	return p.clear()
}

func (p archivePaths) restoreFiles(ctx context.Context) error {
	base := "conversations"
	if p.isTask() {
		base = "runs"
	}
	dirs, err := os.ReadDir(filepath.Join(p.stage, base))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		source := filepath.Join(p.stage, base, dir.Name())
		dest := filepath.Join(p.project, base, dir.Name())
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		// Only an archived row can reach here. Debris from interrupted restorations is disposable.
		if err = fileio.RemoveAll(dest); err != nil {
			return err
		}
		if err = fileio.Rename(source, dest); err != nil {
			return err
		}
		// Even with long paths, Git for Windows stops at a Git folder it is handed
		// (--git-dir, GIT_DIR, or clone's own index-pack) past 220 characters
		// (MAX_PATH-40). The stage lies deeper than the run, so the export is
		// rebuilt where it runs.
		if p.isTask() {
			if err = restoreExport(ctx, dest); err != nil {
				return err
			}
		}
	}
	return nil
}
func restoreExport(ctx context.Context, dir string) error {
	bundle := filepath.Join(dir, "export.bundle")
	if _, err := os.Stat(bundle); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := archiveGit(ctx, dir, "clone", "--quiet", "--no-checkout", "--no-local", "--", bundle, "export"); err != nil {
		return err
	}
	export := filepath.Join(dir, "export")
	if err := archiveGit(ctx, export, "fetch", "--quiet", "--no-tags", "--", bundle, "HEAD"); err != nil {
		return err
	}
	if err := archiveGit(ctx, export, "checkout", "--detach", "FETCH_HEAD"); err != nil {
		return err
	}
	if err := archiveGit(ctx, export, "remote", "remove", "origin"); err != nil {
		return err
	}
	if err := archiveGit(ctx, export, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--", bundle, "+refs/*:refs/*"); err != nil {
		return err
	}
	return removeFile(bundle)
}

// dead ends the name of an archive that goes with its row in the database. Without the row nothing else tells of it.
const dead = ".delete"

func (p archivePaths) discard(ctx context.Context, db *store.Store) error {
	if err := checkPending(db, p.id); err != nil {
		return err
	}
	for _, path := range []string{p.pack, p.loose} {
		if err := renameThere(path, path+dead); err != nil {
			return errors.Join(err, p.undelete())
		}
	}
	if err := db.DeleteArchived(p.id); err != nil {
		return errors.Join(err, p.undelete())
	}
	return p.bury(ctx)
}

// undelete gives an archive its name back whose row stayed.
func (p archivePaths) undelete() error {
	return errors.Join(renameThere(p.pack+dead, p.pack), renameThere(p.loose+dead, p.loose))
}

// bury removes what an item leaves whose row is gone. The files of one that was not compressed yet go before what tells of them.
func (p archivePaths) bury(ctx context.Context) error {
	// Without this file they went already.
	if err := p.readProject(filepath.Join(p.loose+dead, "project.key")); err == nil {
		if err := p.removeSources(ctx, false); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return errors.Join(fileio.RemoveAll(p.loose+dead), removeFile(p.pack+dead))
}

// renameThere renames what is there.
func renameThere(from, to string) error {
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return fileio.Rename(from, to)
}

// discard deletes an archived item for good. A conversation started without a project takes its own folder along, unless
// one that forked off goes on in it. The folder goes after the archive, so a failure leaves no conversation without its
// files, and names the folder left.
func (a *consoleAPI) discard(ctx context.Context, p archivePaths, item store.ArchiveItem) error {
	if err := p.discard(ctx, a.db); err != nil {
		return err
	}
	if !config.IsPlayground(a.profile, item.Repo) {
		return nil
	}
	if used, err := a.db.HasConversations(item.Repo); err != nil || used {
		return err
	}
	if err := fileio.RemoveAll(item.Repo); err != nil {
		return lang.Errorf("%s를 지웠지만 플레이그라운드 폴더 %s를 지우지 못했습니다: %w", item.ID, item.Repo, err)
	}
	return nil
}

var errActive = lang.Errorf("실행 중인 항목은 보관할 수 없습니다")

// Automatic retention leaves open questions alone. Manual retention also holds
// their writers until the item is archived, including recently closed tabs.
func (a *consoleAPI) holdForArchive(p archivePaths, automatic bool) (int, func(bool) error, error) {
	if !automatic {
		a.takenUp(p.id)
	} else if a.conversations.Attentions()[p.id].State == "wait" {
		return 0, nil, errActive
	} else if err := a.db.CheckLeft(p.id); err != nil {
		return 0, nil, err
	}
	if p.isTask() {
		return 0, func(bool) error { return nil }, nil
	}
	n, release, err := a.conversations.HoldSides(p.id, automatic)
	if release == nil && err == nil {
		err = errActive
	}
	return n, release, err
}

// archiveItem archives an item at once, but for compressing its files, which the caller sees to. It tells how many questions
// on the side go with the conversation: those are not kept.
func (a *consoleAPI) archiveItem(ctx context.Context, item store.ArchiveItem, automatic bool) (sides int, err error) {
	p, err := itemPaths(a.home, item)
	if err != nil {
		return 0, err
	}
	finish, err := a.reserve(p, automatic)
	if err != nil {
		return 0, err
	}
	defer func() { err = finish(err) }()
	if err = checkPending(a.db, p.id); err != nil {
		return 0, err
	}
	if item.ArchivedAt != "" {
		return 0, lang.Errorf("%s 이미 보관됨", p.id)
	}
	if err = fileio.EnsurePrivateDirectory(filepath.Join(a.home, "archive")); err != nil {
		return 0, err
	}
	sides, release, err := a.holdForArchive(p, automatic)
	if err != nil {
		return 0, err
	}
	var archived bool
	defer func() { err = errors.Join(err, release(archived)) }()
	said, err := a.conversations.Said(ctx, p.id, func(store.Said) bool { return true })
	if err != nil {
		return 0, err
	}
	done, files, err := a.clearFolder(ctx, p)
	if err != nil {
		return 0, err
	}
	err = p.shelve(a.db, item, store.Left{Said: said, Changes: files}, automatic)
	now, readErr := a.db.ArchiveItem(p.id)
	archived = now.ArchivedAt != ""
	err = errors.Join(err, readErr, done(readErr != nil || archived))
	a.attend(p.id)
	if err != nil || p.isTask() {
		return 0, err
	}
	// An archived conversation keeps no shell; the item lock keeps new tabs from opening.
	// The archive stands if a shell is not cleaned up; that shows as the conversation's notice.
	a.conversations.CloseTerminals(p.id)
	a.conversations.Browser.Forget(p.id)
	return sides, nil
}

// reserve keeps an item at rest until finish, which is given what came of it.
func (a *consoleAPI) reserve(p archivePaths, automatic bool) (finish func(error) error, err error) {
	if p.isTask() {
		release, ok, err := a.db.TryLockTask(p.id)
		if err == nil && !ok {
			err = errActive
		}
		return func(err error) error { return errors.Join(err, release()) }, err
	}
	wake := a.conversations.Reserve(p.id, automatic)
	if wake == nil {
		return nil, errActive
	}
	return func(err error) error {
		wakeErr := wake()
		if wakeErr != nil && err == nil { // A failed wake cannot undo an already published archive.
			a.output.report(lang.Errorf("%s 보관 후 미뤄 둔 Task 결과 보고 시작 실패", p.id), wakeErr)
			return nil
		}
		return errors.Join(err, wakeErr)
	}, nil
}

// clearFolder takes the worktree of a conversation out of the way. The caller tells whether it was archived.
func (a *consoleAPI) clearFolder(ctx context.Context, p archivePaths) (done func(archived bool) error, files int, err error) {
	if p.isTask() {
		return func(bool) error { return nil }, 0, nil
	}
	return a.conversations.ArchiveWorktree(ctx, p.id)
}

func archiveKind(id string) string {
	if strings.HasPrefix(id, "C-") {
		return "conversation"
	}
	return "task"
}

func checkPending(db *store.Store, id string) error {
	item, err := db.ArchiveItem(id)
	if err == nil && item.LandingPending {
		return &apiError{409, lang.Errorf("%s 반영 결과가 미확정이라 보관하거나 삭제할 수 없습니다", id)}
	}
	return err
}
