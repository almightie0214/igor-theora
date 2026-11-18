package agent

type ReplyResult struct {
	Action      string        `json:"action"`
	Text        string        `json:"text,omitempty"`
	DraftAction *DraftAction  `json:"draft_action,omitempty"`
	Decision    *DesignChoice `json:"decision,omitempty"`
	TaskAnswers []TaskAnswer  `json:"task_answers,omitempty"`
}
