package agent

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Clients must be able to display and answer question cards before receiving them.
type DesignChoice struct {
	Kind      string           `json:"kind,omitempty"`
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
	if err := checkDesignChoiceKind(choice); err != nil {
		return nil, err
	}
	for _, question := range choice.Questions {
		if err := checkDesignQuestion(question); err != nil {
			return nil, err
		}
	}
	return choice, nil
}

func parseDesignerChoice(raw json.RawMessage) (*DesignChoice, error) {
	choice, err := ParseDesignChoice(raw)
	if err != nil {
		return nil, err
	}
	if choice.Kind == "register" {
		return nil, errors.New("register decision is reserved for the engine")
	}
	return choice, nil
}

func checkDesignChoiceKind(choice *DesignChoice) error {
	switch choice.Kind {
	case "":
		return nil
	case "draft", "revise", "register":
	default:
		return errors.New("unknown decision kind")
	}
	if len(choice.Questions) != 1 || len(choice.Questions[0].Options) != 2 {
		return errors.New("decision kind requires one question with go and later options")
	}
	for _, option := range choice.Questions[0].Options {
		if option.ID != "go" && option.ID != "later" {
			return errors.New("decision kind requires go and later option ids")
		}
	}
	return nil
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

// Line breaks or padding would move the question-title boundary in answer lines.
func choiceLine(text string, low, high int) bool {
	return choiceText(text, low, high) && strings.TrimSpace(text) == text && !strings.ContainsAny(text, "\r\n")
}
