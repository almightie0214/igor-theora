package flow

// InvestigationPlan is interpreted by Flow's workflow boundary, never executed
// as arbitrary Graph JSON, shell, SQL, or new authority.
type InvestigationPlan struct {
	Source           string
	ResultDigest     [32]byte
	ExpectedRevision GraphRevision
	Guidance         string
	ResumeCondition  InvestigationResumeCondition
	Evidence         []string
	Prerequisite     *InvestigationPrerequisite `json:",omitempty"`
}

type InvestigationPrerequisite struct {
	Reason, Work, Result, Role, Input, Output string
}

// The supported predicate is exact owner-held input content, not an arbitrary
// model assertion such as "tests passed". All continuation guards also apply.
type InvestigationResumeCondition struct {
	Input  string
	Digest [32]byte
}

type InvestigationContinuation struct {
	SourceRun, Command, Artifact string
	Digest                       [32]byte
	Guidance                     string
}
