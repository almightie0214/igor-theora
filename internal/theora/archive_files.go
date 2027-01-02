package theora

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

var itemID = regexp.MustCompile(`^[CT]-[1-9][0-9]*$`)

type archivePaths struct {
	id, project, pack string
	stage             string // what is being written or unpacked, of no use once that ended
	loose             string // the rows of an archived item whose files are not compressed yet
}

func pathsOf(home, key, id string) archivePaths {
	parent := filepath.Join(home, "archive", key)
	return archivePaths{id: id, project: filepath.Join(home, "projects", key), pack: filepath.Join(parent, id+".tar.gz"), stage: filepath.Join(parent, "."+id+".tmp"), loose: filepath.Join(parent, id+".loose")}
}

func itemPaths(home string, item store.ArchiveItem) (archivePaths, error) {
	if !itemID.MatchString(item.ID) {
		return archivePaths{}, lang.Errorf("잘못된 보관 번호 %q", item.ID)
	}
	key, err := taskloop.ProjectKey(item.Repo)
	if err != nil {
		return archivePaths{}, err
	}
	p := pathsOf(home, key, item.ID)
	if err := plainDirectories(home, filepath.Dir(p.pack)); err != nil {
		return p, err
	}
	if item.Dir != "" {
		origin := filepath.Dir(filepath.Dir(item.Dir))
		if fileio.NormalizedPath(filepath.Dir(origin)) != fileio.NormalizedPath(filepath.Join(home, "projects")) {
			return p, lang.Errorf("잘못된 저장 위치 %s", item.Dir)
		}
		p.project = origin
	}
	return p, p.checkProject()
}

func plainDirectories(base, dir string) error {
	rel, err := filepath.Rel(base, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return lang.Errorf("잘못된 보관 경로 %s", dir)
	}
	current := base
	for _, name := range strings.Split(rel, string(os.PathSeparator)) {
		current = filepath.Join(current, name)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return lang.Errorf("실제 폴더가 아닌 보관 경로 %s", current)
		}
	}
	return nil
}
func (p archivePaths) checkProject() error {
	home := filepath.Dir(filepath.Dir(filepath.Dir(p.pack)))
	base := "conversations"
	if p.isTask() {
		base = "runs"
	}
	return errors.Join(plainDirectories(home, filepath.Join(p.project, base)), plainDirectories(home, filepath.Join(p.project, "internal.git")))
}
func (p *archivePaths) readProject(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	key := string(data)
	if !filepath.IsLocal(key) || filepath.Base(key) != key || key == "." {
		return lang.Errorf("잘못된 보관 프로젝트 %q", key)
	}
	p.project = filepath.Join(filepath.Dir(p.project), key)
	return p.checkProject()
}
func (p archivePaths) isTask() bool { return strings.HasPrefix(p.id, "T-") }
func (p archivePaths) sources() ([]string, error) {
	if !p.isTask() {
		return []string{filepath.Join("conversations", p.id)}, nil
	}
	entries, err := os.ReadDir(filepath.Join(p.project, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var dirs []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), p.id+"-") {
			dirs = append(dirs, filepath.Join("runs", e.Name()))
		}
	}
	return dirs, err
}

func (p archivePaths) allowed(name string) bool {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	parts := strings.Split(name, "/")
	if p.isTask() {
		return len(parts) == 3 && parts[0] == "runs" && strings.HasPrefix(parts[1], p.id+"-") && taskArchiveFile(parts[2])
	}
	if len(parts) < 3 || parts[0] != "conversations" || parts[1] != p.id {
		return false
	}
	switch {
	case parts[2] == "turns.git":
		return len(parts) > 3
	case len(parts) == 3:
		return conversationArchiveFile(parts[2])
	}
	return slices.Contains(conversationFolders, parts[2]) && len(parts) == 4
}

// A part of the conversation the person went back over has a history of its own.
func conversationArchiveFile(f string) bool {
	return f == "transcript.jsonl" || f == conversation.ReviewFile || strings.HasPrefix(f, "transcript.history.") && strings.HasSuffix(f, ".md")
}

// conversationFolders are the folders of a conversation whose files go into its archive:
// what the person attached, also to words not sent yet, the canvas, and the records of work handed to another model.
var conversationFolders = []string{"images", "files", "canvas", "drafts", conversation.WorkFolder}

func taskArchiveFile(f string) bool {
	if strings.HasPrefix(f, "transcript-") {
		return strings.HasSuffix(f, ".jsonl") || strings.HasSuffix(f, ".history.md")
	}
	return f == "result.json" || f == "worktree-update.json" || f == "export.bundle"
}

func tarFile(t *tar.Writer, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return lang.Errorf("일반 파일이 아님: %s", path)
	}
	if err = t.WriteHeader(&tar.Header{Name: name, Size: info.Size(), Mode: 0600}); err != nil {
		return err
	}
	_, err = io.Copy(t, f)
	return err
}

func (p archivePaths) addSource(t *tar.Writer, rel string) error {
	dir := filepath.Join(p.project, rel)
	if err := plainDirectories(p.project, dir); err != nil {
		return err
	}
	if !p.isTask() {
		for _, sub := range conversationFolders {
			if err := plainDirectories(dir, filepath.Join(dir, sub)); err != nil {
				return err
			}
		}
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if path == dir && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		local, err := filepath.Rel(p.project, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir {
				if sub, _ := filepath.Rel(dir, path); p.isTask() || !slices.Contains(conversationFolders, sub) && local != filepath.Join(rel, "turns.git") && !strings.HasPrefix(local, filepath.Join(rel, "turns.git")+string(filepath.Separator)) {
					return filepath.SkipDir
				}
				return nil
			}
			return t.WriteHeader(&tar.Header{Name: filepath.ToSlash(rel), Typeflag: tar.TypeDir, Mode: 0700})
		}
		name := filepath.ToSlash(local)
		if !p.allowed(name) {
			return nil
		}
		if !d.Type().IsRegular() {
			return lang.Errorf("지원하지 않는 보관 파일: %s", path)
		}
		return tarFile(t, path, name)
	})
}

// untilDone is a writer that fails once ctx ended.
type untilDone struct {
	io.Writer
	ctx context.Context
}

func (w untilDone) Write(data []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(data)
}

func (p archivePaths) writePack(ctx context.Context, dirs []string) (string, error) {
	_, err := os.Stat(filepath.Join(p.loose, resumable))
	goesOn := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	tmp := filepath.Join(p.stage, "new.tar.gz")
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	// Git compressed much of it already, and the default level takes twice as long to save 7 % more of the rest.
	gz, err := gzip.NewWriterLevel(untilDone{io.MultiWriter(f, digest), ctx}, gzip.BestSpeed)
	if err != nil {
		return "", errors.Join(err, f.Close())
	}
	tw := tar.NewWriter(gz)
	err = tarFile(tw, filepath.Join(p.loose, "rows.jsonl"), "rows.jsonl")
	if err == nil {
		err = tarFile(tw, filepath.Join(p.loose, "project.key"), "project.key")
	}
	for _, rel := range dirs {
		if err != nil {
			break
		}
		if err = p.addSource(tw, rel); err == nil && goesOn {
			err = p.addExport(ctx, tw, rel)
		}
	}
	bundle := filepath.Join(p.stage, "refs.bundle")
	if _, statErr := os.Stat(bundle); err == nil && !errors.Is(statErr, os.ErrNotExist) {
		err = tarFile(tw, bundle, "refs.bundle")
	}
	if err = errors.Join(err, tw.Close(), gz.Close()); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return "", err
	}
	sum, err := rereads(tmp, digest)
	if err != nil {
		return "", err
	}
	return sum, fileio.Rename(tmp, p.pack)
}

// rereads checks that a file holds what was written to it, and gives its SHA-256.
func rereads(path string, written hash.Hash) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	read := sha256.New()
	_, err = io.Copy(read, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(read.Sum(nil))
	if sum != hex.EncodeToString(written.Sum(nil)) {
		return "", lang.Errorf("보관 파일 재검증 실패")
	}
	return sum, nil
}

func (p archivePaths) validHeader(h *tar.Header) bool {
	if h.Typeflag == tar.TypeDir {
		base, name, ok := strings.Cut(h.Name, "/")
		if !ok || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\\\:") {
			return false
		}
		if p.isTask() {
			return base == "runs" && strings.HasPrefix(name, p.id+"-")
		}
		return base == "conversations" && name == p.id
	}
	return h.Typeflag == tar.TypeReg && (h.Name == "project.key" || h.Name == "rows.jsonl" || p.isTask() && h.Name == "refs.bundle" || p.allowed(h.Name))
}

func (p archivePaths) verified(expected string) (*os.File, error) {
	f, err := os.Open(p.pack)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return nil, lang.Errorf("%s 보관 파일의 검증값이 다릅니다", p.id)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	ok = true
	return f, nil
}
func (p archivePaths) unpack(f io.Reader) error {
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if !p.validHeader(h) {
			return lang.Errorf("잘못된 보관 항목 %q", h.Name)
		}
		path := filepath.Join(p.stage, filepath.FromSlash(h.Name))
		if h.Typeflag == tar.TypeDir {
			if err = os.MkdirAll(path, 0700); err != nil {
				return err
			}
			continue
		}
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, tr)
		err = errors.Join(err, out.Close())
		if err != nil {
			return err
		}
	}
	// tar stops at its end marker; gzip validates its checksum at EOF.
	n, err := io.Copy(io.Discard, gz)
	if err == nil && n != 0 {
		return lang.Errorf("tar 끝 뒤에 추가 데이터가 있음")
	}
	return err
}
