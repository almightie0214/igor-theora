package agent

import (
	"strings"
	"testing"
)

func TestSubmitWithoutRoundFindingsTakesEmptyDispositions(t *testing.T) {
	t.Parallel()
	round := BuildRoundMessage(1, "gate output without findings", nil)
	if strings.Contains(round, "# Findings") {
		t.Fatalf("round 1 message has a findings section: %s", round)
	}
	for _, name := range []string{"round 1", "empty round message"} {
		message := round
		if name == "empty round message" {
			message = ""
		}
		t.Run(name, func(t *testing.T) {
			if err := validateSubmit(Submit{Summary: "done", TestsRun: []string{}, Dispositions: []Disposition{}}, message); err != nil {
				t.Fatal(err)
			}
			if err := validateSubmit(Submit{Summary: "done", TestsRun: []string{}}, message); err != nil {
				t.Fatal(err)
			}
			err := validateSubmit(Submit{Summary: "done", TestsRun: []string{}, Dispositions: []Disposition{{Finding: 1, Action: "fixed", Reason: "prior attempt"}}}, message)
			want := `this round has no "# Findings" section; submit dispositions as []`
			if err == nil || err.Error() != want {
				t.Fatalf("error=%v", err)
			}
		})
	}
	findingsRound := BuildRoundMessage(2, "", []Finding{{Summary: "one"}, {Summary: "two"}})
	if err := validateSubmit(Submit{Summary: "done", TestsRun: []string{}, Dispositions: []Disposition{
		{Finding: 1, Action: "fixed", Reason: "tested"},
		{Finding: 2, Action: "rejected", Reason: "not a defect"},
	}}, findingsRound); err != nil {
		t.Fatal(err)
	}
	err := validateSubmit(Submit{Summary: "done", TestsRun: []string{}, Dispositions: []Disposition{{Finding: 1, Action: "fixed", Reason: "only one"}}}, findingsRound)
	if err == nil || err.Error() != "dispositions must cover every finding exactly once" {
		t.Fatalf("partial dispositions error=%v", err)
	}
	err = validateSubmit(Submit{Summary: "done", TestsRun: []string{}}, findingsRound)
	if err == nil || err.Error() != "dispositions must cover every finding exactly once" {
		t.Fatalf("missing dispositions error=%v", err)
	}
	err = validateSubmit(Submit{Summary: "done", TestsRun: []string{}, Dispositions: []Disposition{{Finding: 1, Action: "later", Reason: "bad action"}}}, findingsRound)
	if err == nil || err.Error() != "disposition action must be fixed or rejected" {
		t.Fatalf("findings round action error=%v", err)
	}
}
