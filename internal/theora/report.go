package theora

import (
	"cmp"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// report is what the person can hand on when something is wrong: what runs here, the checks, and the last errors that the
// console told of. Of an error it has only what outgoing lets through. It goes nowhere by itself, and the person reads and
// changes it first.
func (a *consoleAPI) report(r *http.Request) (any, error) {
	l := a.language()
	hide := func(what string) string { return "‹" + what + "›" }
	out := outgoing{l, hide(l.Say("가림")), []string{a.home, filepath.Join(a.profile, ".theora")}}
	lines := []string{systemVersion() + " " + runtime.GOARCH, r.UserAgent(), ""}
	var names []string
	for _, c := range a.checks(r.Context()) {
		names = append(names, c.own...)
		problem := c.Problem
		if c.err != nil {
			problem = out.error(c.err)
		}
		lines = append(lines, c.title+": "+cmp.Or(problem, c.Value))
		for _, more := range c.more {
			lines = append(lines, "  "+out.error(more))
		}
	}
	lines = append(lines, "", l.Say("마지막 오류"))
	errors := a.output.lastErrors()
	for _, e := range errors {
		lines = append(lines, e.At.Format("01-02 15:04:05 ")+out.error(e.err))
	}
	if len(errors) == 0 {
		lines = append(lines, l.Say("콘솔을 켠 뒤로 없습니다"))
	}
	text := strings.Join(lines, "\n") + "\n"
	text = regexp.MustCompile(`(?i)([\\/])`+regexp.QuoteMeta(filepath.Base(a.profile))+`\b`).ReplaceAllString(text, "${1}"+hide(l.Say("이름")))
	for _, name := range names {
		text = strings.ReplaceAll(text, name, hide(l.Say("이름")))
	}
	return map[string]string{"text": mailAddress.ReplaceAllString(text, hide(l.Say("이메일")))}, nil
}

// Version is the release that this program came in. The build of the setup sets it, and one from source has none.
var Version string

// ownVersion tells the release and the commit it was built from.
func ownVersion(l lang.Language) string {
	text := cmp.Or(Version, l.Say("소스에서 빌드함"))
	info, _ := debug.ReadBuildInfo()
	if info == nil {
		return text
	}
	built := map[string]string{}
	for _, s := range info.Settings {
		built[s.Key] = s.Value
	}
	if revision := built["vcs.revision"]; revision != "" {
		text += fmt.Sprintf(" (%.7s)", revision)
	}
	if Version == "" && built["vcs.modified"] == "true" {
		text += " · " + l.Say("커밋하지 않은 변경 있음")
	}
	return text
}

var mailAddress = regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)
