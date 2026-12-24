package gitops

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// PushTo gives where a push to the address of a repository's origin goes, and the option it needs, empty for none. Of an
// address that it serves on this PC Git starts the receiving side itself, as the person and with none of the settings of
// the command, and that side runs what the repository there names. So Git tells which address is one, the push goes to the
// very folder that was looked at, by the same rule as any repository, and what cannot be looked at gets no push. A server
// is up to who runs it.
func PushTo(ctx context.Context, repo, address string) (to, receive string, err error) {
	from, err := findPlaces(repo)
	if err == nil {
		err = from.checkSettings(ctx) // Asking Git about the address runs with them.
	}
	if err != nil {
		return "", "", err
	}
	chosen, err := from.chosen(ctx)
	if err != nil {
		return "", "", err
	}
	protocol, host, path, err := from.reach(ctx, address)
	if err != nil {
		return "", "", err
	}
	if protocol == "ssh" {
		err = from.elsewhere(ctx, address, host, chosen)
	}
	if err != nil || protocol != "file" {
		return address, "", err
	}
	p, err := from.receiver(path)
	if err != nil {
		return "", "", err
	}
	p.strange = !chosen
	if err = p.checkSettings(ctx); err != nil {
		return "", "", err
	}
	if _, own := p.trusted(ctx); own {
		return p.folder, "", nil
	}
	exe, err := Executable()
	return p.folder, otherSide("receive-pack", exe, noHooks), err
}

// chosen tells whether the person alone said where origin is. Settings from outside the repository do not tell.
func (p *places) chosen(ctx context.Context) (bool, error) {
	settings, err := p.list(ctx)
	mine := false
	for _, s := range settings {
		if s.key == "remote.origin.url" || s.key == "remote.origin.pushurl" {
			if !s.own {
				return false, err
			}
			mine = true
		}
	}
	return mine, err
}

// lineBreak is one in an address, also as Git reads it from its number. It would put words of the address among the
// answers of Git and SSH, which are read by the line.
var lineBreak = regexp.MustCompile(`(?i)[\r\n]|%0[ad]`)

var notNative = regexp.MustCompile(`protocol '[^']*' is not supported`)

// reach asks Git how it would connect to an address: "file" for a path that it serves itself, and an empty protocol for one
// that it leaves to another program, as with HTTP.
func (p *places) reach(ctx context.Context, address string) (protocol, host, path string, err error) {
	if lineBreak.MatchString(address) {
		return "", "", "", lang.Errorf("push 주소에 줄바꿈이 들어 있어 보내지 않습니다")
	}
	out, err := p.git(ctx, "fetch-pack", "--diag-url", address)
	if err != nil {
		if notNative.MatchString(err.Error()) {
			err = nil
		}
		return "", "", "", err
	}
	_, out, _ = strings.Cut(out, "\nDiag: protocol=")
	protocol, out, _ = strings.Cut(out, "\n")
	out, path, _ = strings.Cut(out, "\nDiag: path=")
	_, host, _ = strings.Cut(out, "=")
	host, _, _ = strings.Cut(host, "\n")
	return protocol, host, strings.TrimSuffix(path, "\n"), nil
}

// receiver finds the repository that Git opens for a path, trying what Git tries.
func (p *places) receiver(path string) (*places, error) {
	unknown := lang.Errorf("push를 받을 이 PC의 저장소를 찾지 못해 보내지 않습니다: %s", path)
	base, err := realPath(p.repo)
	if err != nil {
		return nil, err
	}
	path = filepath.FromSlash(path)
	if drive := strings.TrimPrefix(path, string(filepath.Separator)); filepath.VolumeName(drive) != "" {
		path = drive
	}
	if volume := filepath.VolumeName(path); len(volume) == 2 && !filepath.IsAbs(path) { // From the drive's current folder on.
		if !strings.EqualFold(volume, filepath.VolumeName(base)) {
			return nil, unknown
		}
		path = cmp.Or(path[len(volume):], ".")
	}
	if runtime.GOOS == "windows" {
		path = filepath.Clean(path) // Windows takes .. by the text, Linux from where a link led.
	}
	for _, end := range []string{"/.git", "", ".git/.git", ".git"} {
		found := place{}
		parent, name := filepath.Split(strings.TrimRight(path, string(filepath.Separator)) + filepath.FromSlash(end))
		if parent, err = p.kept.follow(&found, base, parent); err != nil {
			continue
		}
		folder, err := p.kept.gitFolder(&found, parent, name)
		if err != nil {
			continue
		}
		if _, err = os.Stat(filepath.Join(folder, "HEAD")); err != nil {
			continue
		}
		if _, err = os.Lstat(filepath.Join(folder, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return nil, unknown // Given the folder itself, Git would open that one.
		}
		if err = p.kept.read(&found, folder); err != nil {
			return nil, err
		}
		to, err := findPlaces(folder)
		if err != nil {
			return nil, err
		}
		found.top = folder
		to.folder, to.all = folder, append([]place{found}, to.all...)
		return to, nil
	}
	return nil, unknown
}

// elsewhere refuses an address that SSH takes back to this PC, where the receiving side runs with the person's account and
// cannot be looked at. The person may have a server here with an account of its own.
func (p *places) elsewhere(ctx context.Context, address, host string, chosen bool) error {
	host, account, relayed, err := p.sshTarget(ctx, address, host)
	if err != nil {
		return err
	}
	found, err := net.DefaultResolver.LookupIPAddr(ctx, strings.Trim(host, "[]"))
	if err != nil && !relayed && !chosen {
		return lang.Errorf("push 주소의 서버 %s가 이 PC인지 확인하지 못해 보내지 않습니다: %w", host, err)
	}
	own, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(found, func(a net.IPAddr) bool {
		return a.IP.IsLoopback() || a.IP.IsUnspecified() || slices.ContainsFunc(own, func(n net.Addr) bool {
			at, ok := n.(*net.IPNet)
			return ok && at.IP.Equal(a.IP)
		})
	}) {
		return ctx.Err()
	}
	me, err := user.Current()
	if err != nil {
		return err
	}
	if chosen && account != "" && !strings.EqualFold(account, me.Username[strings.LastIndexByte(me.Username, '\\')+1:]) {
		return nil
	}
	return lang.Errorf("push 주소가 SSH로 이 PC에 돌아옵니다(%s). 받는 저장소의 훅과 설정을 확인할 수 없어 보내지 않습니다. 주소를 그 저장소의 폴더 경로로 바꾸세요", host)
}

// sshTarget asks the person's SSH where it would go for an address, by which account and whether over another server. host
// is what Git reads in the address, which stands when their SSH cannot tell.
func (p *places) sshTarget(ctx context.Context, address, host string) (target, account string, relayed bool, err error) {
	host = host[strings.LastIndexByte(host, '@')+1:]
	ssh := p.sshCommand(ctx)
	if ssh == "" {
		return host, "", false, nil
	}
	cmd, err := projectCommand(ctx, p.repo, "-c", "safe.bareRepository=explicit", "ls-remote", "--", address)
	if err != nil {
		return "", "", false, err
	}
	cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=>&2 "+ssh+" -G", "GIT_SSH_VARIANT=ssh")
	var said bytes.Buffer
	cmd.Stderr = &said
	_ = cmd.Run() // With -G it tells where it would go and does not, which Git takes for a failure.
	for line := range strings.Lines(said.String()) {
		switch key, value, _ := strings.Cut(strings.TrimSpace(line), " "); key {
		case "hostname":
			host = value
		case "user":
			account = value
		case "proxycommand", "proxyjump":
			relayed = relayed || value != "none"
		}
	}
	return host, account, relayed, ctx.Err()
}

// sshCommand is what Git starts for SSH, empty for one that cannot tell where it goes.
func (p *places) sshCommand(ctx context.Context) string {
	command, variant := os.Getenv("GIT_SSH_COMMAND"), os.Getenv("GIT_SSH_VARIANT")
	if command == "" {
		command, _ = p.git(ctx, "config", "--get", "core.sshCommand") // It fails when there is none.
		command = strings.TrimSpace(command)
	}
	if program := os.Getenv("GIT_SSH"); command == "" && program != "" {
		command = "'" + strings.ReplaceAll(program, "'", `'\''`) + "'"
	}
	if variant == "" {
		variant, _ = p.git(ctx, "config", "--get", "ssh.variant")
	}
	if text := strings.ToLower(command + " " + variant); strings.Contains(text, "plink") || strings.Contains(text, "putty") || strings.Contains(text, "simple") {
		return ""
	}
	return cmp.Or(command, "ssh")
}

type skippedKey struct{}

// NoteSkipped has the commands made in a context add to a list the folders of hooks that they leave out because a model
// could have written them.
func NoteSkipped(ctx context.Context, folders *[]string) context.Context {
	return context.WithValue(ctx, skippedKey{}, folders)
}

// trusted finds the hooks for a command that Theora runs by itself, and whether they run.
func (p *places) trusted(ctx context.Context) (dir string, own bool) {
	dir, own = p.hooks(ctx)
	folders, _ := ctx.Value(skippedKey{}).(*[]string)
	if own || folders == nil || slices.Contains(*folders, dir) {
		return dir, own
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) || slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return !entry.IsDir() && filepath.Ext(entry.Name()) != ".sample"
	}) {
		*folders = append(*folders, dir)
	}
	return dir, false
}
