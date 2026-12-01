package store

import (
	"encoding/json"
	"fmt"
)

// MergedReviewRun은 id 오름차순 run에서 지정 병합에 이른 독립 리뷰를 고른다.
func MergedReviewRun(runs []Run, mergedCommit string) (int64, error) {
	if mergedCommit == "" {
		return 0, nil
	}
	attempt := 0
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if attempt == 0 {
			if run.Stage != "merge" || run.Status != "succeeded" {
				continue
			}
			var result struct {
				New string `json:"new"`
			}
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return 0, fmt.Errorf("merge run %d result: %w", run.ID, err)
			}
			if result.New == mergedCommit {
				attempt = run.Attempt
			}
			continue
		}
		if run.Attempt != attempt || run.Stage == "prepare" {
			break
		}
		if run.Stage == "review" && run.Status == "succeeded" && run.ParentRun == 0 {
			return run.ID, nil
		}
	}
	return 0, nil
}
