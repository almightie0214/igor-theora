package gate

import (
	"maps"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Comparison is shared with the coordinator. Output tails belong to the verdict's check evidence.
type Comparison struct {
	NewFailures    []string     `json:"new_failures"`
	BaseFailures   BaseFailures `json:"base_failures"`
	UnusableChecks []string     `json:"unusable_checks"`
	Fixed          []string     `json:"fixed,omitempty"`
}

type BaseFailures struct {
	Keys         []string         `json:"keys"`
	ExcludedFrom []CheckExclusion `json:"excluded_from"`
}

type CheckExclusion struct {
	Stage   string   `json:"stage"`
	Index   int      `json:"index"`
	Command string   `json:"command"`
	Keys    []string `json:"keys"`
}

func (c CheckResult) commandFailure() bool {
	return slices.Contains(c.Keys, "cmd:"+c.Command)
}

func (v *Verdict) setBaseline(base []CheckResult) {
	keys := []string{}
	v.NewFailures = []string{}
	v.UnusableChecks = []string{}
	for _, c := range base {
		if len(c.Keys) == 0 {
			continue
		}
		v.BaseChecks = append(v.BaseChecks, c)
		keys = append(keys, c.Keys...)
		if c.commandFailure() {
			v.UnusableChecks = append(v.UnusableChecks, c.Command)
		}
	}
	slices.Sort(keys)
	v.BaseFailures = BaseFailures{Keys: slices.Compact(keys), ExcludedFrom: []CheckExclusion{}}
}

func (v *Verdict) sameBaseCheck(c CheckResult) CheckResult {
	for _, b := range v.BaseChecks {
		if b.Stage == c.Stage && b.Index == c.Index {
			return b
		}
	}
	return CheckResult{}
}

func (v *Verdict) compareCheck(c *CheckResult) {
	unusable := v.sameBaseCheck(*c).commandFailure()
	var excluded []string
	for _, key := range c.Keys {
		_, known := slices.BinarySearch(v.BaseFailures.Keys, key)
		if known && (!strings.HasPrefix(key, "cmd:") || unusable) {
			excluded = append(excluded, key)
		} else if !unusable {
			c.NewFailures = append(c.NewFailures, key)
			if !slices.Contains(v.NewFailures, key) {
				v.NewFailures = append(v.NewFailures, key)
			}
		}
	}
	if len(excluded) > 0 {
		v.BaseFailures.ExcludedFrom = append(v.BaseFailures.ExcludedFrom, CheckExclusion{Stage: c.Stage, Index: c.Index, Command: c.Command, Keys: excluded})
	}
}

// Only a comparable rerun can establish a fix. Any check still observing the
// test, including pinned acceptance, rules it out regardless of execution order.
func (v *Verdict) recordFixes() {
	fixed := map[string]bool{}
	for _, c := range v.Checks {
		if c.Stopped != "" || c.commandFailure() {
			continue
		}
		prior := v.sameBaseCheck(c)
		if prior.commandFailure() && len(c.Keys) > 0 {
			continue
		}
		for _, key := range prior.Keys {
			fixed[key] = true
		}
	}
	for _, c := range v.BaseFailures.ExcludedFrom {
		for _, key := range c.Keys {
			delete(fixed, key)
		}
	}
	v.Fixed = slices.Sorted(maps.Keys(fixed))
}

func BaselineNote(results []CheckResult) string {
	var lines []string
	for _, c := range results {
		if len(c.Keys) == 0 {
			continue
		}
		action := "기준선 키를 빼고 계속함"
		if c.commandFailure() {
			action = "이 검사를 판정에서 빼고 계속함"
		}
		lines = append(lines, c.Stage+" · "+c.Command+" ("+sandbox.Outcome(c.Exit, c.Stopped)+") · "+strings.Join(c.Keys, ", ")+" · "+action+"\n"+strings.TrimSpace(c.Tail))
	}
	if len(lines) == 0 {
		return ""
	}
	return "원래 코드에서 실패한 검사\n" + strings.Join(lines, "\n")
}
