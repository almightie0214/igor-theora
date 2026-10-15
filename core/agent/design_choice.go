package agent

import (
	"encoding/json"
	"errors"
	"regexp"
	"unicode/utf8"
)

// DesignChoice is a terminal question, not permission to perform a draft action.
// Its producer remains disabled until clients can display and answer cards.
type DesignChoice struct {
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
	if choice == nil || !choiceText(choice.Title, 1, 160) || !choiceText(choice.Description, 0, 400) {
		return nil, errors.New("decision requires a title within 160 runes and description within 400 runes")
	}
	if len(choice.Options) < 2 || len(choice.Options) > 5 {
		return nil, errors.New("decision requires 2–5 options")
	}
	ids := make(map[string]bool)
	for _, option := range choice.Options {
		if !regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`).MatchString(option.ID) || ids[option.ID] {
			return nil, errors.New("decision option ids must be unique ASCII identifiers within 40 bytes")
		}
		if !choiceText(option.Label, 1, 120) || !choiceText(option.Description, 0, 400) {
			return nil, errors.New("decision option label or description is outside its rune limit")
		}
		ids[option.ID] = true
	}
	if !ids[choice.Recommended] {
		return nil, errors.New("decision recommended must identify exactly one option")
	}
	return choice, nil
}

func choiceText(text string, low, high int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) >= low && utf8.RuneCountInString(text) <= high
}
