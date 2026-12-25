package github

import (
	"context"
	"regexp"
	"strconv"
)

// MergePull is the tool that merges a pull request, which nothing takes back.
const MergePull = "merge_pull_request"

// Wish is a pull request that a person asks for.
type Wish struct {
	Branch string `json:"branch"`
	Base   string `json:"base"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Draft  bool   `json:"draft"`
}

// numbered finds the number of a pull request in its address: the tools that write give nothing else to know it by.
var numbered = regexp.MustCompile(`/pull/([0-9]+)$`)

// Create makes a pull request and gives its number.
func (r Repository) Create(ctx context.Context, w Wish) (int, error) {
	var got struct {
		URL  string `json:"url"`
		Page string `json:"html_url"`
	}
	if err := r.ask(ctx, createPull, map[string]any{"head": w.Branch, "base": w.Base, "title": w.Title, "body": w.Body, "draft": w.Draft}, &got); err != nil {
		return 0, err
	}
	for _, address := range []string{got.URL, got.Page} {
		if found := numbered.FindStringSubmatch(address); found != nil {
			return strconv.Atoi(found[1])
		}
	}
	return 0, &Failure{Why: Refused, Said: got.URL + got.Page}
}

// Finish ends the draft of a pull request.
func (r Repository) Finish(ctx context.Context, number int) error {
	return r.ask(ctx, updatePull, map[string]any{"pullNumber": number, "draft": false}, new(any))
}

// Merge merges a pull request as long as its last commit is the one that the person saw. How is merge, squash or rebase.
func (r Repository) Merge(ctx context.Context, number int, commit, how string) error {
	var got struct {
		Merged  bool   `json:"merged"`
		Message string `json:"message"`
	}
	err := r.ask(ctx, MergePull, map[string]any{"pullNumber": number, "merge_method": how, "expectedHeadSha": commit}, &got)
	if err == nil && !got.Merged {
		return &Failure{Why: Refused, Said: got.Message}
	}
	return err
}
