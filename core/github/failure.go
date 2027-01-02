package github

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Failure is why GitHub did not do what it was asked.
type Failure struct {
	Why string `json:"why"`
	// Until is when GitHub takes calls again, zero when it did not tell.
	Until  time.Time `json:"until,omitzero"`
	Said   string    `json:"said,omitempty"`   // as GitHub or its server put it
	Server string    `json:"server,omitempty"` // the name of the MCP server that was asked
}

// What a Failure is because of.
const (
	NoToken     = "token"       // GitHub does not take the token, or there is none
	NoAccess    = "access"      // the token does not reach the repository or what is asked of it
	Limited     = "limit"       // too many calls
	Offline     = "offline"     // no answer came
	Moved       = "moved"       // the pull request has other commits than the person saw
	Refused     = "refused"     // GitHub does not do it; only its words tell why
	Unavailable = "unavailable" // the GitHub server that is on does not offer the tool
)

func (f *Failure) Error() string { return "GitHub: " + f.Why + ": " + f.Said }

var (
	// answered finds the status of an answer of GitHub in the words of its server: … PUT https://api.github.com/…: 405 …
	answered = regexp.MustCompile(`(?:https?://\S+: |status code: )([45]\d\d)\b`)
	// unsent is how Go tells that a request got no answer: Get "https://api.github.com/…": no such host
	unsent  = regexp.MustCompile(`\b(?:Get|Post|Put|Patch) "https?://`)
	limited = regexp.MustCompile(`rate limit exceeded|\[rate reset in |\[retry after `)
	wait    = regexp.MustCompile(`(?:[Rr]etry after|rate reset in) ([0-9hms.]+[hms])`)
)

// Refusal reads why a tool did not do what it was asked. The server gives nothing but words.
func Refusal(said string, now time.Time) *Failure {
	f := &Failure{Why: Refused, Said: strings.TrimSpace(said)}
	if limited.MatchString(said) {
		f.Why = Limited
		if left := wait.FindStringSubmatch(said); left != nil {
			if d, err := time.ParseDuration(left[1]); err == nil {
				f.Until = now.Add(d)
			}
		}
		return f
	}
	if status := answered.FindStringSubmatch(said); status != nil {
		switch code, _ := strconv.Atoi(status[1]); code {
		case 401:
			f.Why = NoToken
		case 403, 404:
			f.Why = NoAccess
		case 409:
			f.Why = Moved
		case 500, 502, 503, 504:
			f.Why = Offline
		}
	} else if unsent.MatchString(said) {
		f.Why = Offline
	}
	return f
}

// Reads tells whether a tool changes nothing at GitHub.
func Reads(tool string) bool { return tool == listPulls || tool == readPull || tool == actionsList }
