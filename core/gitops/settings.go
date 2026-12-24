package gitops

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
)

// harmless are the names, as git config --list prints them, that Git may take from a file that a model could write. They
// say how Git shows, joins and stores what is in the repository itself. None of them starts a program of Theora's
// commands, opens a file elsewhere, or tells which password goes where and what is checked on the way. Any other name of
// Git's is refused, one that a later Git brings too.
var harmless = regexp.MustCompile(`^(` + strings.Join([]string{
	`(add|advice|am|apply|author|blame|branch|checkout|clean|color|column|commit|commitgraph|committer|feature|format|grep|gui|i18n|index|log|maintenance|notes|pack|pager|pretty|rebase|repack|rerere|safe|splitindex|stash|status|tag|user|versionsort|worktree)\..+`,
	`core\.(abbrev|autocrlf|bare|bigfilethreshold|checkroundtripencoding|checkstat|commentchar|commentstring|commitgraph|compression|createobject|deltabasecachelimit|eol|filemode|filesreflocktimeout|fscache|fsmonitorhookversion|fsync|fsyncmethod|fsyncobjectfiles|hidedotfiles|hookspath|ignorecase|ignorestat|logallrefupdates|longpaths|loosecompression|maxtreedepth|multipackindex|notesref|packedgitlimit|packedgitwindowsize|packedrefstimeout|pager|precomposeunicode|prefersymlinkrefs|preloadindex|quotepath|repositoryformatversion|safecrlf|sharedrepository|sparsecheckout|sparsecheckoutcone|splitindex|symlinks|trustctime|untrackedcache|usereplacerefs|warnambiguousrefs|whitespace|wslcompat)`,
	`diff\.(algorithm|autorefreshindex|colormoved|colormovedws|context|dirstat|dstprefix|guitool|ignoresubmodules|indentheuristic|interhunkcontext|mnemonicprefix|noprefix|relative|renamelimit|renames|srcprefix|statgraphwidth|statnamewidth|submodule|suppressblankempty|tool|trustexitcode|wordregex|wserrorhighlight)`,
	`diff\..+\.(algorithm|binary|cachetextconv|trustexitcode|wordregex|xfuncname)`,
	`(diff|merge)tool\.[a-z]+`,
	`extensions\.(compatobjectformat|noop|noop-v1|objectformat|partialclone|preciousobjects|relativeworktrees|submodulepathconfig|worktreeconfig)`,
	`fetch\.(all|fsckobjects|negotiationalgorithm|output|parallel|prune|prunetags|recursesubmodules|showforcedupdates|unpacklimit|writecommitgraph)`,
	`gc\.(.+\.)?(aggressivedepth|aggressivewindow|auto|autodetach|autopacklimit|bigpackthreshold|cruftpacks|logexpiry|maxcruftsize|packrefs|pruneexpire|reflogexpire|reflogexpireunreachable|rerereresolved|rerereunresolved|worktreepruneexpire|writecommitgraph)`,
	`gpg\.(format|mintrustlevel)`,
	`http\.(.+\.)?(lowspeedlimit|lowspeedtime|maxrequests|maxretries|maxretrytime|minsessions|postbuffer|retryafter|version)`,
	`init\.default[a-z]+`,
	// Those that Git LFS itself takes from a file in the commits, and what it writes when it is used.
	`lfs\.(allowincompletepush|fetchexclude|fetchinclude|gitprotocol|locksverify|pushurl|repositoryformatversion|skipdownloaderrors|url)|lfs\..+\.(access|locksverify)`,
	`merge\.[a-z]+|merge\..+\.(name|recursive)`,
	`protocol\.version`,
	`pull\.(autostash|ff|rebase)`,
	`push\.(autosetupremote|default|followtags|gpgsign|negotiate|recursesubmodules|usebitmaps|useforceifincludes)`,
	`receive\.(advertiseatomic|advertisepushoptions|autogc|denycurrentbranch|denydeletecurrent|denydeletes|denynonfastforwards|fsckobjects|hiderefs|keepalive|maxinputsize|procreceiverefs|shallowupdate|unpacklimit|updateserverinfo)`,
	`remote\.pushdefault|remote\..+\.(fetch|followremotehead|gh-resolved|glab-resolved|lfsurl|mirror|partialclonefilter|promisor|prune|prunetags|push|pushurl|serveroption|skipdefaultupdate|skipfetchall|tagopt|url)`,
	`sendemail\.(.+\.)?(annotate|bcc|cc|chainreplyto|confirm|envelopesender|from|signedoffbycc|suppresscc|suppressfrom|thread|to|validate|xmailer)`,
	`submodule\.(.+\.)?(active|alternateerrorstrategy|alternatelocation|branch|fetchjobs|fetchrecursesubmodules|gitdir|ignore|propagatebranches|recurse|url)`,
	`transfer\.(advertiseobjectinfo|advertisesid|credentialsinurl|fsckobjects|hiderefs|unpacklimit)`,
	`uploadpack\.(allow[a-z0-9]+|hiderefs|keepalive)`,
	`windows\.appendatomically`,
}, "|") + `)$`)

// setting is one that a repository gives, by its name as Git prints it. own tells that no model could have written it.
type setting struct {
	key, value, file string
	own              bool
}

func (s setting) harmless() bool {
	switch {
	case s.key == "core.fsmonitor":
		return s.value == "true" || s.value == "false" // Otherwise it is a program.
	case s.key == "extensions.refstorage":
		return s.value == "files" || s.value == "reftable" // It may name a folder with it.
	case s.key == "user.signingkey":
		return !strings.ContainsAny(s.value, `/\`) // Otherwise it may name a file, on another computer too.
	case strings.HasPrefix(s.key, "submodule.") && strings.HasSuffix(s.key, ".update"):
		return !strings.HasPrefix(s.value, "!")
	}
	return harmless.MatchString(s.key)
}

// sections are those that Git has settings in, and Git LFS, which may come with it. What another program calls its own
// there, Git does not read.
var sections = sync.OnceValue(func() (known []string) {
	exe, err := Executable()
	if err != nil {
		return nil
	}
	out, err := Command(context.Background(), exe, "help", "--config").Output()
	if err != nil {
		return nil
	}
	for name := range strings.Lines(string(out)) {
		section, _, _ := strings.Cut(strings.ToLower(name), ".")
		known = append(known, section)
	}
	slices.Sort(known)
	return append(slices.Compact(known), "lfs")
})

// foreign tells that a setting is none that Git reads.
func (s setting) foreign() bool {
	section, _, _ := strings.Cut(s.key, ".")
	known := sections()
	return known != nil && !slices.Contains(known, section)
}

func (s setting) includes() bool {
	return strings.HasPrefix(s.key, "include.") || strings.HasPrefix(s.key, "includeif.")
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
	if slices.ContainsFunc(settings, func(s setting) bool { return s.includes() && !s.own }) {
		for i := range settings { // Whoever wrote the file, a model may have chosen it for this repository.
			settings[i].own = false
		}
	}
	return settings, nil
}

var (
	sectionLine = regexp.MustCompile(`^\[([0-9A-Za-z.-]+)(?:[ \t]+"([^"\\]*)")?\]$`)
	settingLine = regexp.MustCompile(`^([A-Za-z][0-9A-Za-z-]*)[ \t]*(?:=[ \t]*(.*))?$`)
)

// plain tells that Git takes only harmless settings from a text, when all its lines are of the common form.
func plain(text string) bool {
	section := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if found := sectionLine.FindStringSubmatch(line); found != nil {
			section = strings.ToLower(found[1]) + "."
			if found[2] != "" {
				section += found[2] + "."
			}
			continue
		}
		found := settingLine.FindStringSubmatch(line)
		if found == nil || section == "" || strings.HasSuffix(line, `\`) { // Such a line goes on in the next.
			return false
		}
		s := setting{key: section + strings.ToLower(found[1]), value: found[2]}
		// Only Git knows what a quoted value is, which matters where the name alone does not decide.
		if !s.harmless() || strings.Contains(s.value, `"`) && !harmless.MatchString(s.key) {
			return false
		}
	}
	return true
}

var includeWord = regexp.MustCompile(`(?i)include`)

// doubtful tells whether the text of the settings must be read by Git to know that it takes nothing from elsewhere.
func (p *places) doubtful() (bool, error) {
	for _, found := range p.all {
		for _, file := range found.settings {
			text, err := os.ReadFile(file)
			if err != nil {
				return true, err
			}
			if own := p.own(file); own && includeWord.Match(text) || !own && !plain(string(text)) {
				return true, nil
			}
		}
	}
	return false, nil
}

// checkSettings refuses a repository in which a model may have set anything but what is harmless. It starts Git to read the
// settings only when it must.
func (p *places) checkSettings(ctx context.Context) error {
	if doubt, err := p.doubtful(); err != nil || !doubt {
		return err
	}
	settings, err := p.list(ctx)
	if err != nil {
		return err
	}
	for _, s := range settings {
		if s.own || s.harmless() || s.includes() || s.foreign() {
			continue
		}
		if s.key == "core.worktree" { // Git sets it itself in a submodule.
			top, err := p.git(ctx, "rev-parse", "--path-format=absolute", "--show-toplevel")
			if err != nil {
				return err
			}
			if top, err = realPath(strings.TrimSpace(top)); err == nil && top == p.top {
				continue
			}
		}
		return lang.Errorf("이 저장소의 Git 설정 `%s`이 모델이 쓸 수 있던 파일(%s)에 적혀 있습니다. 저장소 설정은 프로그램을 실행하거나, 암호를 다루고 보내는 길이나 파일을 쓰는 자리를 바꿀 수 있어, 그런 파일에서는 해가 없다고 확인한 설정만 받습니다. 이 설정은 거기에 들지 않아 이 저장소에서는 그 설정이 듣는 일을 하지 않습니다. 내용을 살펴보고 그 파일에서 지우세요. 직접 정한 것이면 git config --global로 옮기세요", s.key, filepath.Clean(s.file))
	}
	return nil
}
