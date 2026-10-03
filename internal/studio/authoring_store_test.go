package studio

import (
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
)

func authoringEditFixture() AuthoringEdit {
	input := "Build A and then B; C can be independent."
	return AuthoringEdit{Project: "project", Case: "case", Principal: "operator", Command: "create", Input: input,
		Source: AuthoringSource{Kind: "issue_draft", ID: "issue-10", Revision: "original", Digest: sha256.Sum256([]byte(input))},
		Draft: AuthoringDraft{Goal: AuthoringGoal{Title: "Goal"}, GoalRevision: 1, Tasks: []AuthoringTask{
			{Key: "a", Title: "A", Content: "Implement A", SourceGoalRevision: 1},
			{Key: "b", Title: "B", Content: "Implement B", SourceGoalRevision: 1, Predecessors: []string{"a"}},
		}}}
}

func TestAuthoringRevisionReplayStaleAndReopen(t *testing.T) {
	ctx := context.Background()
	db, store := openJournal(t, filepath.Join(t.TempDir(), "authoring.sqlite"))
	edit := authoringEditFixture()
	first, err := store.SaveAuthoringDraft(ctx, edit)
	if err != nil {
		t.Fatal(err)
	}
	first.Draft.Tasks[0].Title = "caller mutation"
	replay, err := store.SaveAuthoringDraft(ctx, edit)
	if err != nil || replay.Draft.Tasks[0].Title != "A" {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	edit.Command = "edit"
	edit.ExpectedRevision = 1
	edit.Draft.Goal.Title = "Changed Goal"
	edit.Draft.GoalRevision = 2
	next, err := store.SaveAuthoringDraft(ctx, edit)
	if err != nil || next.Draft.Tasks[1].SourceGoalRevision != 1 || next.Draft.Tasks[1].Content != "Implement B" {
		t.Fatalf("Goal edit lost Task: %+v %v", next, err)
	}
	edit.Command = "stale-second-tab"
	if _, err := store.SaveAuthoringDraft(ctx, edit); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	reopened, err := OpenStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.QueryAuthoringDraft(ctx, edit.Project, edit.Case, edit.Principal, 0)
	if err != nil || stored.Digest != next.Digest || stored.Revision != 2 {
		t.Fatalf("reopen: %+v %v", stored, err)
	}
	if _, err := reopened.QueryAuthoringDraft(ctx, edit.Project, edit.Case, "other", 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign principal: %v", err)
	}
}

func TestAuthoringRoomSourceIsActualSharedMessage(t *testing.T) {
	ctx := context.Background()
	_, store := openJournal(t, filepath.Join(t.TempDir(), "source.sqlite"))
	room, err := store.CreateRoom(ctx, "project", "room")
	if err != nil {
		t.Fatal(err)
	}
	lane, err := store.CreateLane(ctx, room, "agent", "role", "lane")
	if err != nil {
		t.Fatal(err)
	}
	edit := authoringEditFixture()
	entry, err := store.Append(ctx, AppendCommand{Lane: lane, Command: "message", Visibility: Private, Body: edit.Input})
	if err != nil {
		t.Fatal(err)
	}
	edit.Source.Kind = "room_message"
	edit.Source.Room = room.ID
	edit.Source.Message = strconv.FormatInt(entry.Sequence, 10)
	if _, err := store.SaveAuthoringDraft(ctx, edit); err == nil {
		t.Fatal("accepted private source")
	}
	entry, err = store.Append(ctx, AppendCommand{Lane: lane, Command: "shared", Visibility: Shared, Body: edit.Input})
	if err != nil {
		t.Fatal(err)
	}
	edit.Source.Message = strconv.FormatInt(entry.Sequence, 10)
	if _, err := store.SaveAuthoringDraft(ctx, edit); err != nil {
		t.Fatal(err)
	}
	edit.Case, edit.Command, edit.Project = "foreign", "foreign", "other-project"
	if _, err := store.SaveAuthoringDraft(ctx, edit); err == nil {
		t.Fatal("accepted foreign Room")
	}
}

func TestAuthoringDeletedKeysCannotRetargetDependencies(t *testing.T) {
	ctx := context.Background()
	_, store := openJournal(t, filepath.Join(t.TempDir(), "keys.sqlite"))
	edit := authoringEditFixture()
	if _, err := store.SaveAuthoringDraft(ctx, edit); err != nil {
		t.Fatal(err)
	}
	edit.ExpectedRevision, edit.Command = 1, "delete"
	edit.Draft.Tasks = edit.Draft.Tasks[1:]
	if _, err := store.SaveAuthoringDraft(ctx, edit); err != nil {
		t.Fatal(err)
	}
	edit.ExpectedRevision, edit.Command = 2, "reuse"
	edit.Draft.Tasks = append(edit.Draft.Tasks, AuthoringTask{Key: "a", Title: "Different Task", Content: "Not original A", SourceGoalRevision: 1})
	if _, err := store.SaveAuthoringDraft(ctx, edit); !errors.Is(err, ErrConflict) {
		t.Fatal("deleted key retargeted dependency", err)
	}
}

func TestAuthoringModelCannotStampAuthorityOrRevision(t *testing.T) {
	for _, raw := range []string{
		`{"Goal":{"Title":"A"},"GoalRevision":2}`,
		`{"Goal":{"Title":"A"},"Tasks":[{"Key":"a","SourceGoalRevision":2}]}`,
		`{"Goal":{"Title":"A"},"Decision":"approved"}`,
		`{"Goal":{"Title":"A"},"Tools":["workspace.write"]}`,
	} {
		if _, err := ParseAuthoringProposal([]byte(raw), 1); err == nil {
			t.Fatal("accepted model authority", raw)
		}
	}
	draft, err := ParseAuthoringProposal([]byte(`{"Goal":{"Title":"A"},"Tasks":[{"Key":"a","Title":"A","Content":"body","Predecessors":[]}],"Questions":["Which target?"]}`), 3)
	if err != nil || draft.GoalRevision != 3 || draft.Tasks[0].SourceGoalRevision != 3 {
		t.Fatal("owner revision not bound", draft, err)
	}
}

func TestAuthoringModelEdgesRequireEvidence(t *testing.T) {
	raw := `{"Goal":{"Title":"A"},"Tasks":[{"Key":"a"},{"Key":"b","Predecessors":["a"]}],"Dependencies":[]}`
	if _, err := ParseAuthoringProposal([]byte(raw), 1); err == nil {
		t.Fatal("model edge without evidence accepted")
	}
	raw = `{"Goal":{"Title":"A"},"Tasks":[{"Key":"a"},{"Key":"b","Predecessors":["a"]}],"Dependencies":[{"From":"a","To":"b","Evidence":"source says A then B","Uncertainty":"verify whether hard prerequisite"}]}`
	draft, err := ParseAuthoringProposal([]byte(raw), 1)
	if err != nil || draft.Tasks[0].Predecessors == nil {
		t.Fatal("evidence or independent predecessor normalization", draft, err)
	}
}
