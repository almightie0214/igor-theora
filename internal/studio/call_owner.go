package studio

// CallOwner binds one provider call to a real admitted source. An authoring
// source is not a nullable or synthetic Studio Run. The selection ID is CallID.
type CallOwner struct {
	Kind      string
	Project   string
	Studio    StudioCallBinding    `json:",omitzero"`
	Authoring AuthoringCallBinding `json:",omitzero"`
}

type StudioCallBinding struct {
	AgentRun   AgentRunID
	Execution  string
	Epoch      int64
	ClaimToken string
}

type AuthoringCallBinding struct {
	Case        string
	Revision    uint64
	InputDigest [32]byte
	Principal   string
	Authority   string
	RoleDigest  [32]byte
}

func (owner CallOwner) validate() error {
	if !validKey(owner.Project) {
		return ErrConflict
	}
	switch owner.Kind {
	case "studio":
		if owner.Authoring != (AuthoringCallBinding{}) || !validKey(string(owner.Studio.AgentRun)) || !validIdentityText(owner.Studio.Execution) || owner.Studio.Epoch <= 0 || !validIdentityText(owner.Studio.ClaimToken) {
			return ErrConflict
		}
	case "authoring":
		if owner.Studio != (StudioCallBinding{}) {
			return ErrConflict
		}
		return owner.Authoring.validate()
	default:
		return ErrConflict
	}
	return nil
}

func (source AuthoringCallBinding) validate() error {
	if !validKey(source.Case) || source.Revision == 0 || source.InputDigest == ([32]byte{}) || !validKey(source.Principal) || !validKey(source.Authority) || source.RoleDigest == ([32]byte{}) {
		return ErrConflict
	}
	return nil
}

func studioCallOwner(binding CallBinding) CallOwner {
	return CallOwner{Kind: "studio", Project: binding.Project, Studio: StudioCallBinding{
		AgentRun: AgentRunID(binding.AgentRun), Execution: binding.RunID, Epoch: binding.Epoch, ClaimToken: binding.ClaimToken}}
}
