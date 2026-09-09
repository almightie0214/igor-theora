package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
)

var ErrProcessAuthority = errors.New("process approval operator authority required")
var ErrProcessProfileStale = errors.New("process profile or risk notice stale: query supported profiles")

// ProcessCaller is resolved by authenticated server composition, never decoded
// from a client/Agent command. PolicyRevision is the current Project authority
// revision, not a claim made by the approving model. Like PolicyCaller, this is
// an in-process trust boundary; it does not authenticate HTTP sessions itself.
type ProcessCaller struct {
	Project, Principal, PolicyRevision string
	Operator                           bool
}

func (c ProcessCaller) validate(project string) error {
	if !c.Operator || c.Project != project || !validKey(c.Project) || !validKey(c.Principal) || !validKey(c.PolicyRevision) {
		return ErrProcessAuthority
	}
	return nil
}

// ProcessProfile describes an approval option, not native activation evidence.
// Approval never enables a Tool, bypasses Crew deny, or grants spawn authority.
type ProcessProfile struct {
	ID, Platform string
	Revision     uint64
	RiskRevision string
	RiskNotice   string
	Limits       string
	Activation   string
	RiskDigest   [32]byte
}

// ProcessProfiles returns detached exact revision options from the process ADR.
// The digest covers the complete user-visible notice, limits and profile pair.
func ProcessProfiles() []ProcessProfile {
	profiles := []ProcessProfile{
		{ID: "trusted-local-windows", Platform: "windows/amd64", Revision: 1,
			Limits: "Exact child handle; Job Object assignment before resume; kill-on-job-close; no breakaway. Job Objects manage lifetime, not file or credential isolation."},
		{ID: "trusted-local-linux", Platform: "linux/amd64", Revision: 1,
			Limits: "Separate process group; exact child Wait and group termination. setsid/daemonize can escape the group; hostile descendant containment is not guaranteed and uncertain effects remain effect_unknown."},
	}
	for i := range profiles {
		p := &profiles[i]
		p.RiskRevision = ProcessRiskRevision
		p.RiskNotice = "Trusted-local executes trusted code with host user authority, NOT a sandbox or enforced read-only execution. Code can access Flow/Crew/Studio databases, other workspaces, Git metadata/integration refs, same-user credentials and the network. Explicit environment filtering does not isolate same-user credentials. Malicious code or Projects requiring enforced write isolation must not use this profile. Build/test and Skill scripts are also code execution. Approval does not grant integration authority."
		p.Limits += " Effective Tool Set and exact workspace/scratch binding remain required; read-only Reviewer processes are denied. Explicit environment/stdio, bounded output and durable dispatch/effect reconciliation remain mandatory. Revocation blocks new dispatch; it is not proof of termination or resource release."
		p.Activation = "Selection and approval only; dispatch requires platform-native validation, current authority, exact binding and existing executor safety gates. No fallback or automatic activation."
		raw, _ := json.Marshal(*p)
		p.RiskDigest = sha256.Sum256(raw)
	}
	return profiles
}

func processProfile(id, platform string, revision uint64) (ProcessProfile, error) {
	for _, p := range ProcessProfiles() {
		if p.ID == id && p.Platform == platform && p.Revision == revision {
			return p, nil
		}
	}
	return ProcessProfile{}, ErrProcessProfileStale
}
