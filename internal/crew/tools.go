package crew

import "slices"

type ToolID string

// ToolAuthority is selected from trusted Agent configuration, never model or
// Skill instructions. Common, Role and Agent grants are unioned; Deny wins.
type ToolAuthority struct {
	Common []ToolID
	Role   []ToolID
	Agent  []ToolID
	Deny   []ToolID
}

// ToolScopes contains explicit allowlists selected by the trusted caller for
// this invocation. Origin is Node execution scope or approved Room request scope.
// Nil/empty means no permission, not unrestricted. Deny aggregates scope denies.
// ActiveCapabilities lists enabled Tools, not model capability names.
type ToolScopes struct {
	Project            []ToolID
	RoomVisibility     []ToolID
	Origin             []ToolID
	ActiveCapabilities []ToolID
	Deny               []ToolID
}

// EffectiveToolSet is an immutable, sorted broker allowlist. Its zero value
// denies everything. This is Tool exposure policy, not OS/process isolation.
type EffectiveToolSet struct {
	tools []ToolID
}

// Tools returns a detached list; mutating it cannot change broker decisions.
func (s EffectiveToolSet) Tools() []ToolID { return slices.Clone(s.tools) }

func (s EffectiveToolSet) Allows(id ToolID) bool {
	_, ok := slices.BinarySearch(s.tools, id)
	return ok
}

// ResolveEffectiveTools performs no I/O or dispatch. The catalog must contain
// only registered Agent-facing broker Tools, never Flow internal executors.
// Caller binds role, authority and scopes to the selected Agent/Project revision;
// this pure calculation does not authenticate identities or resolve revisions.
// Unknown references are omitted, duplicate grants collapse, malformed identities
// and duplicate catalog entries fail without a partial result. Reviewer and
// Conductor exposure is capped at their read/submission Tools even if
// configuration grants more.
func ResolveEffectiveTools(role RoleID, catalog []ToolID, authority ToolAuthority, scopes ToolScopes) (EffectiveToolSet, error) {
	if err := addIdentity(map[RoleID]bool{}, role, true, "role"); err != nil {
		return EffectiveToolSet{}, err
	}
	registered := make(map[ToolID]bool, len(catalog))
	for _, id := range catalog {
		if err := addIdentity(registered, id, true, "tool"); err != nil {
			return EffectiveToolSet{}, err
		}
	}
	lists := [][]ToolID{authority.Common, authority.Role, authority.Agent, authority.Deny,
		scopes.Project, scopes.RoomVisibility, scopes.Origin, scopes.ActiveCapabilities, scopes.Deny}
	for _, list := range lists {
		for _, id := range list {
			if err := addIdentity(map[ToolID]bool{}, id, true, "tool reference"); err != nil {
				return EffectiveToolSet{}, err
			}
		}
	}
	var result EffectiveToolSet
	for _, id := range catalog {
		if toolAllowed(id, role, authority, scopes) {
			result.tools = append(result.tools, id)
		}
	}
	slices.Sort(result.tools)
	return result, nil
}

func toolAllowed(id ToolID, role RoleID, a ToolAuthority, s ToolScopes) bool {
	if role == RoleBudgetConductor {
		return false
	}
	if role == RoleReviewer && !slices.Contains([]ToolID{"context.search", "source.read", "workspace.read", "workspace.diff", "review.submit"}, id) {
		return false
	}
	// Bootstrap Conductor proposes repairs; even broader configured grants cannot
	// turn diagnosis into source writes, review approval or Graph mutation.
	if role == RoleConductor && !slices.Contains([]ToolID{"incident.read", "source.read", "workspace.read", "workspace.diff", "repair.propose"}, id) {
		return false
	}
	if slices.Contains(a.Deny, id) || slices.Contains(s.Deny, id) {
		return false
	}
	granted := slices.Contains(a.Common, id) || slices.Contains(a.Role, id) || slices.Contains(a.Agent, id)
	return granted && slices.Contains(s.Project, id) && slices.Contains(s.RoomVisibility, id) &&
		slices.Contains(s.Origin, id) && slices.Contains(s.ActiveCapabilities, id)
}
