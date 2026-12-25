package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// harmless are the names, as git config --list prints them, that Git may take from a file that a model could write,
// whatever their value. They say how Git shows, joins and stores what is in the repository itself. None of them starts a
// program of Theora's commands, opens a file elsewhere, or tells which password goes where and what is checked on the way.
// Any other name of Git's is refused, one that a later Git brings too, unless limited knows which of its values are harmless.
var harmless = whole(
	`(advice|color|column|pretty)\..+`,
	`(add|am|apply)\.(ignoreerrors|ignorewhitespace|interactive\.usebuiltin|keepcr|messageid|threeway|whitespace)`,
	`(author|committer|user)\.(email|name|useconfigonly)`,
	`blame\.(blankboundary|coloring|date|markignoredlines|markunblamablelines|showemail|showroot)`,
	`branch\.(autosetupmerge|autosetuprebase|sort)|branch\..+\.(description|gerrit[a-z]+|merge|rebase)`,
	`(branch|remote)\..+\.[a-z0-9]+(-[a-z0-9]+)+`, // None of Git's own has a hyphen. Editors and the programs of hosts write such ones.
	`checkout\.(defaultremote|guess|thresholdforparallelism|workers)|clean\.requireforce`,
	`commit\.(cleanup|gpgsign|status|verbose)|commitgraph\.(changedpaths|changedpathsversion|generationversion|maxnewfilters|readchangedpaths)`,
	`core\.(abbrev|autocrlf|bare|bigfilethreshold|checkroundtripencoding|checkstat|commentchar|commentstring|commitgraph|compression|createobject|deltabasecachelimit|eol|filemode|filesreflocktimeout|fscache|fsmonitorhookversion|fsync|fsyncmethod|fsyncobjectfiles|hidedotfiles|ignorecase|ignorestat|logallrefupdates|longpaths|loosecompression|maxtreedepth|multipackindex|notesref|packedgitlimit|packedgitwindowsize|packedrefstimeout|precomposeunicode|prefersymlinkrefs|preloadindex|quotepath|repositoryformatversion|safecrlf|sharedrepository|sparsecheckout|sparsecheckoutcone|splitindex|symlinks|trustctime|untrackedcache|usereplacerefs|warnambiguousrefs|whitespace|wslcompat)`,
	`diff\.(algorithm|autorefreshindex|colormoved|colormovedws|context|dirstat|dstprefix|ignoresubmodules|indentheuristic|interhunkcontext|mnemonicprefix|noprefix|relative|renamelimit|renames|srcprefix|statgraphwidth|statnamewidth|submodule|suppressblankempty|trustexitcode|wordregex|wserrorhighlight)`,
	`diff\..+\.(algorithm|binary|cachetextconv|trustexitcode|wordregex|xfuncname)`,
	`(diff|merge)tool\.(guidefault|hideresolved|keepbackup|keeptemporaries|prompt|trustexitcode|writetotemp)`,
	`extensions\.(compatobjectformat|noop|noop-v1|objectformat|partialclone|preciousobjects|relativeworktrees|submodulepathconfig|worktreeconfig)`,
	`feature\.(experimental|manyfiles)`,
	`fetch\.(all|fsckobjects|negotiationalgorithm|output|parallel|prune|prunetags|recursesubmodules|showforcedupdates|unpacklimit|writecommitgraph)`,
	`format\.(attach|cc|commitlistformat|coverfromdescription|coverletter|encodeemailheaders|filenamemaxlength|forceinbodyfrom|from|headers|mboxrd|noprefix|notes|numbered|pretty|signature|signoff|subjectprefix|thread|to|useautobase)`,
	`gc\.(.+\.)?(aggressivedepth|aggressivewindow|auto|autodetach|autopacklimit|bigpackthreshold|cruftpacks|logexpiry|maxcruftsize|packrefs|pruneexpire|reflogexpire|reflogexpireunreachable|rerereresolved|rerereunresolved|worktreepruneexpire|writecommitgraph)`,
	`gpg\.(format|mintrustlevel)`,
	`grep\.(column|extendedregexp|fallbacktonoindex|fullname|linenumber|patterntype|threads)`,
	`gui\.(autoexplore|blamehistoryctx|commitmsgwidth|copyblamethreshold|diffcontext|displayuntracked|encoding|fastcopyblame|fontdiff|fontui|gcwarning|geometry|matchtrackingbranch|maxfilesdisplayed|maxrecentrepo|newbranchtemplate|pruneduringfetch|stageuntracked|tabsize|textconv|trustmtime|usettk|warndetachedcommit|wmstate)`,
	`http\.(.+\.)?(lowspeedlimit|lowspeedtime|maxrequests|maxretries|maxretrytime|minsessions|postbuffer|retryafter|version)`,
	`i18n\.(commitencoding|logoutputencoding)|index\.(recordendofindexentries|recordoffsettable|skiphash|sparse|threads|version)`,
	`init\.default(branch|objectformat|refformat|submodulepathconfig)`,
	// Those that Git LFS itself takes from a file in the commits, and what it writes when it is used.
	`lfs\.(allowincompletepush|fetchexclude|fetchinclude|gitprotocol|locksverify|repositoryformatversion|skipdownloaderrors)|lfs\..+\.(access|locksverify)`,
	`log\.(abbrevcommit|date|decorate|diffmerges|excludedecoration|follow|graphcolors|initialdecorationset|mailmap|showroot|showsignature)`,
	`maintenance\.(auto|autodetach|strategy)|maintenance\..+\.(auto|batchsize|enabled|schedule|splitfactor)`,
	`merge\.(autostash|branchdesc|conflictstyle|default|defaulttoupstream|directoryrenames|ff|log|renamelimit|renames|renormalize|stat|summary|suppressdest|verbosity|verifysignatures)|merge\..+\.(name|recursive)`,
	`notes\.(displayref|mergestrategy|rewritemode|rewriteref|rewrite\..+|.+\.mergestrategy)`,
	`pack\.(allowpackreuse|compression|deltacachelimit|deltacachesize|depth|indexversion|island|islandcore|packsizelimit|preferbitmaptips|readreverseindex|threads|usebitmapboundarytraversal|usebitmaps|usepathwalk|usesparse|window|windowmemory|writebitmaphashcache|writebitmaplookuptable|writereverseindex)`,
	`protocol\.version|pull\.(autostash|ff|rebase)`,
	`push\.(autosetupremote|default|followtags|gpgsign|negotiate|recursesubmodules|usebitmaps|useforceifincludes)`,
	`rebase\.(abbreviatecommands|autosquash|autostash|backend|forkpoint|instructionformat|maxlabellength|missingcommitscheck|rebasemerges|reschedulefailedexec|stat|updaterefs|usebuiltin)`,
	`receive\.(advertiseatomic|advertisepushoptions|autogc|denycurrentbranch|denydeletecurrent|denydeletes|denynonfastforwards|fsckobjects|hiderefs|keepalive|maxinputsize|procreceiverefs|shallowupdate|unpacklimit|updateserverinfo)`,
	`remote\..+\.(fetch|followremotehead|mirror|partialclonefilter|promisor|prune|prunetags|push|serveroption|skipdefaultupdate|skipfetchall|tagopt)`,
	`repack\.(cruftdepth|cruftthreads|cruftwindow|cruftwindowmemory|midxmustcontaincruft|packkeptobjects|updateserverinfo|usedeltabaseoffset|usedeltaislands|writebitmaps)`,
	`rerere\.(autoupdate|enabled)|safe\.(barerepository|directory)|splitindex\.(maxpercentchange|sharedindexexpire)`,
	`sendemail\.(.+\.)?(annotate|bcc|cc|chainreplyto|confirm|envelopesender|from|signedoffbycc|suppresscc|suppressfrom|thread|to|validate|xmailer)`,
	`stash\.(index|showincludeuntracked|showpatch|showstat|usebuiltin)`,
	`status\.(aheadbehind|branch|comparebranches|displaycommentprefix|relativepaths|renamelimit|renames|short|showstash|showuntrackedfiles|submodulesummary)`,
	`submodule\.(.+\.)?(active|alternateerrorstrategy|alternatelocation|branch|fetchjobs|fetchrecursesubmodules|ignore|propagatebranches|recurse)`,
	`tag\.(forcesignannotated|gpgsign|sort)`,
	`transfer\.(advertiseobjectinfo|advertisesid|credentialsinurl|fsckobjects|hiderefs|unpacklimit)`,
	`uploadpack\.(allowanysha1inwant|allowfilter|allowreachablesha1inwant|allowrefinwant|allowtipsha1inwant|hiderefs|keepalive)`,
	`versionsort\.(prereleasesuffix|suffix)|windows\.appendatomically|worktree\.(guessremote|userelativepaths)`,
)

// limited are the names whose value may name a program, a file elsewhere or a server, with the values that do not.
var limited = []struct{ name, value func(string) bool }{
	// Any other is a program, as is a number that Git cannot read and a word with a letter that only looks like one of these.
	{whole(`core\.fsmonitor|pager\..+`), func(value string) bool { return onOrOff(strings.ToLower(value)) }},
	{whole(`core\.pager`), whole(`|cat|less`)},
	// Whose hooks run is decided for each command.
	{whole(`core\.hookspath`), func(value string) bool { return !fileio.Remote("", value) }},
	// Git runs the script of this name in a folder of its own, or in the one that a path in the name leads to.
	{whole(`(diff|merge)\.(gui)?tool|gui\.spellingdictionary`), whole(`[\w-]*`)},
	{whole(`branch\..+\.mergeoptions`), whole(`( ?--(no-)?(commit|edit|ff|ff-only|log|squash|stat))*`)}, // A strategy is a program.
	{whole(`submodule\..+\.update`), whole(`checkout|merge|none|rebase`)},
	{whole(`extensions\.refstorage`), whole(`files|reftable`)}, // It may name a folder with it.
	{whole(`user\.signingkey`), whole(`[^/\\]*`)},              // Otherwise it may name a file, on another computer too.
	{whole(`blame\.ignorerevsfile|commit\.template|format\.(outputdirectory|signaturefile|suffix)|submodule\..+\.gitdir`), inside},
	// An address: where Theora itself goes with it is looked at there. After ext: comes a command.
	{whole(`branch\..+\.(pushremote|remote)|lfs\.(pushurl|url)|remote\.pushdefault|remote\..+\.(lfsurl|pushurl|url)|submodule\..+\.url`),
		func(value string) bool { return len(value) < 4 || !strings.EqualFold(value[:4], "ext:") }},
}

var onOrOff = whole(`true|false|yes|no|on|off|[01]?`)

// whole matches a text that is one of the patterns from end to end.
func whole(patterns ...string) func(string) bool {
	return regexp.MustCompile(`^(?:` + strings.Join(patterns, "|") + `)$`).MatchString
}

// inside tells that a path stays in the folder that Git takes it from. Git reads the sign before some as another folder.
func inside(path string) bool {
	return path == "" || filepath.IsLocal(path) && !strings.ContainsAny(path[:1], "~%:")
}

// setting is one that a repository gives, by its name as Git prints it. own tells that no model could have written it.
type setting struct {
	key, value, file string
	own              bool
}

func (s setting) harmless() bool {
	for _, l := range limited {
		if l.name(s.key) {
			return l.value(s.value)
		}
	}
	return harmless(s.key)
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
		line = strings.Trim(line, " \t\r\n") // What Git leaves out, and no other space.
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
		// Only Git knows what a value with such signs is, which matters where the name alone does not decide.
		if !s.harmless() || strings.ContainsAny(s.value, `"\#;`) && !harmless(s.key) {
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
	if err := errors.Join(p.unread, p.checkReach(ctx)); err != nil {
		return err
	}
	if doubt, err := p.doubtful(); err != nil {
		return err
	} else if !doubt {
		p.theirs = slices.ContainsFunc(p.all, func(found place) bool {
			return slices.ContainsFunc(found.settings, func(file string) bool { return !p.own(file) })
		})
		return nil
	}
	settings, err := p.list(ctx)
	if err != nil {
		return err
	}
	p.theirs = slices.ContainsFunc(settings, func(s setting) bool { return !s.own })
	for _, s := range settings {
		if s.own || s.harmless() || s.includes() || s.foreign() {
			continue
		}
		if s.key == "core.worktree" { // Git sets it itself in a submodule.
			if p.work != "" {
				continue
			}
			top, err := p.git(ctx, "rev-parse", "--path-format=absolute", "--show-toplevel")
			if err != nil {
				return err
			}
			if top, err = realPath(strings.TrimSuffix(top, "\n")); err == nil && top == p.top {
				continue
			}
		}
		return lang.Errorf("이 저장소의 Git 설정 `%s`이 모델이 쓸 수 있던 파일(%s)에 적혀 있습니다. 저장소 설정은 프로그램을 실행하거나, 암호를 다루고 보내는 길이나 파일을 쓰는 자리를 바꿀 수 있어, 그런 파일에서는 해가 없다고 확인한 설정과 값만 받습니다. 이 설정은 거기에 들지 않아 이 저장소에서는 그 설정이 듣는 일을 하지 않습니다. 내용을 살펴보고 그 파일에서 지우세요. 직접 정한 것이면 git config --global로 옮기세요", s.key, filepath.Clean(s.file))
	}
	return nil
}
