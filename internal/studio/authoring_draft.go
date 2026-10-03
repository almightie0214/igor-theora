package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// AuthoringSource is captured by trusted admission. A missing Room is normal for
// an issue draft; authoring never manufactures a Room, Lane or WorkExecution.
type AuthoringSource struct {
	Kind     string
	ID       string
	Revision string
	Digest   [32]byte
	Room     RoomID `json:",omitempty"`
	Message  string `json:",omitempty"`
}

type AuthoringGoal struct {
	Title       string
	Description string
}

type AuthoringTask struct {
	Key                string
	Title              string
	Content            string
	SourceGoalRevision uint64
	Predecessors       []string
}

// Evidence belongs to the proposal, not to the execution dependency contract.
// A dependency is promoted only as part of the exact approved revision.
type AuthoringDependency struct {
	From        string
	To          string
	Evidence    string
	Uncertainty string
}

type AuthoringDraft struct {
	Goal         AuthoringGoal
	GoalRevision uint64
	Tasks        []AuthoringTask
	Dependencies []AuthoringDependency
	Questions    []string
}

type AuthoringRevision struct {
	Project   string
	Case      string
	Revision  uint64
	Principal string
	Source    AuthoringSource
	Input     string
	Draft     AuthoringDraft
	CallID    string `json:",omitempty"`
	Digest    [32]byte
}

// ParseAuthoringProposal accepts only the source-neutral authoring contract.
// Model text cannot supply source, revision, authority or registration identity.
func ParseAuthoringProposal(raw []byte, goalRevision uint64) (AuthoringDraft, error) {
	var draft AuthoringDraft
	if len(raw) > 256*1024 || !utf8.Valid(raw) {
		return draft, ErrConflict
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var proposal struct {
		Goal  AuthoringGoal
		Tasks []struct {
			Key          string
			Title        string
			Content      string
			Predecessors []string
		}
		Dependencies []AuthoringDependency
		Questions    []string
	}
	if err := decoder.Decode(&proposal); err != nil {
		return AuthoringDraft{}, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return AuthoringDraft{}, ErrConflict
	}
	draft = AuthoringDraft{Goal: proposal.Goal, GoalRevision: goalRevision, Dependencies: proposal.Dependencies, Questions: proposal.Questions}
	for _, task := range proposal.Tasks {
		if task.Predecessors == nil {
			task.Predecessors = []string{}
		}
		draft.Tasks = append(draft.Tasks, AuthoringTask{Key: task.Key, Title: task.Title, Content: task.Content, SourceGoalRevision: goalRevision, Predecessors: task.Predecessors})
	}
	if err := validateAuthoringDraft(draft); err != nil {
		return AuthoringDraft{}, err
	}
	if err := validateProposedDependencies(draft); err != nil {
		return AuthoringDraft{}, err
	}
	return draft, nil
}

// Model dependencies must carry reviewable evidence. Manual draft editing still
// uses the existing compiler validation without a model-evidence requirement.
func validateProposedDependencies(d AuthoringDraft) error {
	type edge struct{ from, to string }
	proposed := map[edge]bool{}
	for _, task := range d.Tasks {
		for _, predecessor := range task.Predecessors {
			proposed[edge{predecessor, task.Key}] = false
		}
	}
	for _, evidence := range d.Dependencies {
		key := edge{evidence.From, evidence.To}
		if _, exists := proposed[key]; !exists {
			return ErrConflict
		}
		proposed[key] = true
	}
	for _, explained := range proposed {
		if !explained {
			return ErrConflict
		}
	}
	return nil
}

func authoringText(text string, limit int, required bool) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, '\x00') &&
		utf8.RuneCountInString(text) <= limit && (!required || strings.TrimSpace(text) != "")
}

// Draft storage permits unresolved references and cycles so the user can edit
// them. The existing compiler remains the registration validation authority.
func validateAuthoringDraft(d AuthoringDraft) error {
	if d.GoalRevision == 0 || !authoringText(d.Goal.Title, 200, false) || !authoringText(d.Goal.Description, 20000, false) || len(d.Tasks) > 100 {
		return ErrConflict
	}
	keys := map[string]bool{}
	for _, task := range d.Tasks {
		if !validKey(task.Key) || keys[task.Key] || task.SourceGoalRevision == 0 || task.SourceGoalRevision > d.GoalRevision {
			return ErrConflict
		}
		if !authoringText(task.Title, 200, false) || !authoringText(task.Content, 20000, false) || len(task.Predecessors) > 100 {
			return ErrConflict
		}
		keys[task.Key] = true
		for _, key := range task.Predecessors {
			if !validKey(key) {
				return ErrConflict
			}
		}
	}
	return validateAuthoringEvidence(d)
}

func validateAuthoringEvidence(d AuthoringDraft) error {
	if len(d.Dependencies) > 10000 || len(d.Questions) > 100 {
		return ErrConflict
	}
	for _, edge := range d.Dependencies {
		if !validKey(edge.From) || !validKey(edge.To) || !authoringText(edge.Evidence, 4000, true) || !authoringText(edge.Uncertainty, 4000, false) {
			return ErrConflict
		}
	}
	for _, question := range d.Questions {
		if !authoringText(question, 4000, true) {
			return ErrConflict
		}
	}
	return nil
}

func authoringRevisionDigest(revision AuthoringRevision) ([32]byte, []byte, error) {
	revision.Digest = [32]byte{}
	raw, err := json.Marshal(revision)
	return sha256.Sum256(raw), raw, err
}
