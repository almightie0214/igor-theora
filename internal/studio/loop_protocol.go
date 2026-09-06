package studio

import (
	"encoding/json"
	"io"
	"strings"
)

// LoopProtocol is a Studio text protocol, not a provider-native Tool capability.
const LoopProtocol = `Return exactly one JSON object. For a Tool: {"kind":"tool","tool":{"name":"workspace.read|workspace.write|source.read","path":"relative path","content":"text","source":"prior call identity","offset":0,"limit":256}}. Only admitted Tools are allowed. For completion: {"kind":"terminal","output":{"contract":"admitted Profile.Output","summary":"nonempty","verdict":"pass|fail","findings":[],"reference":"exact artifact reference"}}. Review requires verdict and findings; other contracts require reference. Never claim Flow acceptance.`

type LoopTool struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Content string `json:"content,omitempty"`
	Source  string `json:"source,omitempty"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// LoopOutput is a submission, not an accepted Flow Artifact.
type LoopOutput struct {
	Contract  string   `json:"contract"`
	Summary   string   `json:"summary"`
	Verdict   string   `json:"verdict,omitempty"`
	Findings  []string `json:"findings,omitzero"`
	Reference string   `json:"reference,omitempty"`
}
type LoopProgressReport struct {
	State      string   `json:"state"`
	Facts      []string `json:"facts"`
	NextAction string   `json:"next_action"`
}

type loopAction struct {
	Progress *LoopProgressReport `json:"progress,omitempty"`
	Kind     string              `json:"kind"`
	Tool     *LoopTool           `json:"tool,omitempty"`
	Output   *LoopOutput         `json:"output,omitempty"`
}

func validateLoopOutput(o *LoopOutput, contract string) error {
	if o.Contract != contract || strings.TrimSpace(o.Summary) == "" {
		return ErrConflict
	}
	switch contract {
	case "findings_and_verdict":
		if (o.Verdict != "pass" && o.Verdict != "fail") || o.Findings == nil || o.Reference != "" {
			return ErrConflict
		}
	case "implementation_result", "revised_artifact":
		if strings.TrimSpace(o.Reference) == "" || o.Verdict != "" || o.Findings != nil {
			return ErrConflict
		}
	default:
		return ErrConflict
	}
	return nil
}

func decodeLoopAction(text, contract string) (a loopAction, err error) {
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	if err = d.Decode(&a); err != nil {
		return
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return a, ErrConflict
	}
	switch a.Kind {
	case "tool":
		if a.Tool == nil || a.Output != nil || a.Tool.Name == "" {
			return a, ErrConflict
		}
	case "terminal":
		if a.Tool != nil || a.Output == nil {
			return a, ErrConflict
		}
		return a, validateLoopOutput(a.Output, contract)
	default:
		return a, ErrConflict
	}
	return
}
