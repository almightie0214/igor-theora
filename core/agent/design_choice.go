package agent

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// DesignChoice is a terminal card of blocking questions, not permission to
// perform a draft action. Its producer remains disabled until clients can
// display and answer cards.
type DesignChoice struct {
	Questions []DesignQuestion `json:"questions"`
}

type DesignQuestion struct {
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	Options     []DesignChoiceOption `json:"options"`
	Recommended string               `json:"recommended"`
}

type DesignChoiceOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// ParseDesignChoice validates the dormant result boundary, not reply arguments.
func ParseDesignChoice(raw json.RawMessage) (*DesignChoice, error) {
	if len(raw) > 16384 {
		return nil, errors.New("decision exceeds 16 KiB")
	}
	var choice *DesignChoice
	if err := decodeArguments(string(raw), &choice); err != nil {
		return nil, err
	}
	if choice == nil || len(choice.Questions) < 1 || len(choice.Questions) > 4 {
		return nil, errors.New("decision requires one to four questions")
	}
	for _, question := range choice.Questions {
		if err := checkDesignQuestion(question); err != nil {
			return nil, err
		}
	}
	return choice, nil
}

func checkDesignQuestion(question DesignQuestion) error {
	if !choiceLine(question.Title, 1, 160) || !choiceText(question.Description, 0, 400) {
		return errors.New("decision question requires a one-line title within 160 runes and description within 400 runes")
	}
	if len(question.Options) < 2 || len(question.Options) > 5 {
		return errors.New("decision question requires 2–5 options")
	}
	ids := make(map[string]bool)
	for _, option := range question.Options {
		if !regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`).MatchString(option.ID) || ids[option.ID] {
			return errors.New("decision option ids must be unique ASCII identifiers within 40 bytes")
		}
		if !choiceLine(option.Label, 1, 120) || !choiceText(option.Description, 0, 400) {
			return errors.New("decision option label or description is outside its rune limit")
		}
		ids[option.ID] = true
	}
	if !ids[question.Recommended] {
		return errors.New("decision recommended must identify exactly one option")
	}
	return nil
}

func choiceText(text string, low, high int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) >= low && utf8.RuneCountInString(text) <= high
}

// choiceLine is a trimmed single-line text: answer lines carry the question
// title at the line start, so a title or label with a line break or padding
// would move that boundary.
func choiceLine(text string, low, high int) bool {
	return choiceText(text, low, high) && strings.TrimSpace(text) == text && !strings.ContainsAny(text, "\r\n")
}
