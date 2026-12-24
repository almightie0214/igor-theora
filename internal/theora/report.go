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
	"unicode"
)

// report is what the person can hand on when something is wrong: what runs here, the checks, and the last errors that the
// console told of. It goes nowhere by itself, and the person reads and changes it first.
func (a *consoleAPI) report(r *http.Request) (any, error) {
	l := a.language()
	lines := []string{"Theora " + programBuild(), systemVersion() + " " + runtime.GOARCH, r.UserAgent(), ""}
	var names []string
	for _, c := range a.checks(r.Context()) {
		names = append(names, c.own...)
		lines = append(lines, c.title+": "+cmp.Or(c.Problem, c.Value))
		for _, more := range c.more {
			lines = append(lines, "  "+strings.ReplaceAll(strings.TrimSpace(more), "\n", "\n  "))
		}
	}
	lines = append(lines, "", l.Say("마지막 오류"))
	errors := a.output.lastErrors()
	for _, e := range errors {
		lines = append(lines, e.At.Format("01-02 15:04:05 ")+e.Error)
	}
	if len(errors) == 0 {
		lines = append(lines, l.Say("콘솔을 켠 뒤로 없습니다"))
	}
	text := strings.Join(lines, "\n") + "\n"
	text = regexp.MustCompile(`(?i)([\\/])`+regexp.QuoteMeta(filepath.Base(a.profile))+`\b`).ReplaceAllString(text, "${1}‹"+l.Say("이름")+"›")
	for _, name := range names {
		text = strings.ReplaceAll(text, name, "‹"+l.Say("이름")+"›")
	}
	text = mailAddress.ReplaceAllString(text, "‹"+l.Say("이메일")+"›")
	return map[string]string{"text": hideKeys(text, "‹"+l.Say("키")+"›")}, nil
}

func programBuild() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "?"
	}
	revision := ""
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			revision = fmt.Sprintf(" (%.7s)", s.Value)
		}
	}
	return info.Main.Version + revision
}

var (
	mailAddress = regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)
	// keyField gives a value the name of a key, and keyWord is what the makers of keys begin them with.
	keyField = regexp.MustCompile(`(?i)((?:key|token|secret|password|passwd|authorization|bearer)["']?(?:\s*[:=]\s*|\s+bearer\s+))("[^"]*"|[^\s"&,}]+)`)
	keyWord  = regexp.MustCompile(`\b(?:sk|pk|rk|gh[opsu]|github_pat|glpat|hf|xox[a-z]|ya29|AIza|AKIA)[-_.\w]{12,}`)
	longWord = regexp.MustCompile(`[0-9A-Za-z]{20,}`)
)

// hideKeys puts sign in the place of all that looks like a key.
func hideKeys(text, sign string) string {
	text = keyField.ReplaceAllString(text, "${1}"+strings.ReplaceAll(sign, "$", "$$"))
	text = keyWord.ReplaceAllString(text, strings.ReplaceAll(sign, "$", "$$"))
	return longWord.ReplaceAllStringFunc(text, func(word string) string {
		if strings.ContainsFunc(word, unicode.IsDigit) && strings.ContainsFunc(word, unicode.IsLetter) {
			return sign
		}
		return word
	})
}
