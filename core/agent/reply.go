package agent

type ReplyResult struct {
	Action      string        `json:"action"`
	Text        string        `json:"text,omitempty"`
	DraftAction *DraftAction  `json:"draft_action,omitempty"`
	Decision    *DesignChoice `json:"decision,omitempty"`
	TaskAnswers []TaskAnswer  `json:"task_answers,omitempty"`
	// Said is the text of earlier responses, shown before the answer and never part of it.
	Said []string `json:"said,omitempty"`
}
