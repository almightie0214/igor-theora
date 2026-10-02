package studio

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoricalUnclassifiedJournalTextNeverSerializes(t *testing.T) {
	db, store := openJournal(t, filepath.Join(t.TempDir(), "historical-public.sqlite"))
	defer db.Close()
	command := manifestFixture(t, store)
	manifest, err := admitSessionFixture(store, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	subscription, _, err := store.SubscribeProjectRunLog(t.Context(), command.Lane.Room.Project, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { subscription.Cancel(); subscription.Wait() }()
	observations := publicBatch("invocation", "item", "event", "PRIVATE_OLD_REASONING")
	observations[0].TextSource = ""
	stored, err := store.appendRunLogBatch(t.Context(), command.Lane, manifest.ID, "dispatch", observations)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case publication := <-subscription.Events():
		assertNoHistoricalText(t, publication)
	case <-time.After(time.Second):
		t.Fatal("missing live publication")
	}
	replay, err := store.ReplayRunLog(t.Context(), command.Lane, manifest.ID, 0, stored.Sequence, 1<<20)
	if err != nil || len(replay) != 1 {
		t.Fatal(replay, err)
	}
	assertNoHistoricalText(t, replay)
	// Raw evidence and exact replay identity are unchanged by display filtering.
	if replay[0].Observations[0].Text != "PRIVATE_OLD_REASONING" {
		t.Fatal("history was rewritten")
	}
	if repeated, err := store.appendRunLogBatch(t.Context(), command.Lane, manifest.ID, "dispatch", observations); err != nil || repeated.Sequence != stored.Sequence {
		t.Fatal(repeated, err)
	}
	origin := manifest.Admission.Origin.WorkExecution
	snapshot, err := store.OpenRunLogSnapshot(t.Context(), command.Lane.Room.Project, origin.Goal, origin.Task)
	if err != nil {
		t.Fatal(err)
	}
	if err := snapshot.SelectCandidates(snapshot.Candidates()); err != nil {
		t.Fatal(err)
	}
	pages := drainRunLogSnapshot(t, snapshot, 1<<20)
	if len(flattenRunLogPages(pages)) == 0 {
		t.Fatal("snapshot lacked stored row")
	}
	assertNoHistoricalText(t, pages)
}

func assertNoHistoricalText(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil || strings.Contains(string(raw), "PRIVATE_OLD_REASONING") {
		t.Fatal(string(raw), err)
	}
}

func TestPublicProjectionRedactsCloudCredentials(t *testing.T) {
	for _, name := range []string{"AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "secret-access-key", "sessionToken"} {
		value := name + "=sensitive-cloud-value"
		observation := RunLogPublicObservation{Kind: "text_append", TextSource: "assistant_commentary", Text: value, Summary: value, Subject: value}
		raw, err := json.Marshal(PublicRunLogObservations([]RunLogPublicObservation{observation}))
		if err != nil || strings.Contains(string(raw), "sensitive-cloud-value") {
			t.Fatalf("credential leaked for %s: %s (%v)", name, raw, err)
		}
		if publicDisplayText(value) != "[보호된 내용 가림]" {
			t.Fatalf("detail credential leaked for %s", name)
		}
	}
}

func TestPublicProjectionRedactsMultilineCredentialJSON(t *testing.T) {
	for _, value := range []string{
		"password: |-\n  MULTILINE_SECRET",
		"password: >+ # folded\n  MULTILINE_SECRET",
		"password: |\n  MULTILINE_SECRET\n  SECRET_CONTINUATION\npublic: safe",
		"```json\n{\n  \"password\":\n    \"MULTILINE_SECRET\"\n}\n```",
		"{\"password\":\n \"MULTILINE_SECRET\"}",
		"{\"safe\":[{\"AWS_SESSION_TOKEN\":\n \"MULTILINE_SECRET\"}]}",
		"{\"authorization\":{\"value\":\n \"MULTILINE_SECRET\"}}",
	} {
		if got := publicDisplayText(value); strings.Contains(got, "MULTILINE_SECRET") {
			t.Fatalf("structured credential leaked: %s", got)
		}
	}
}
