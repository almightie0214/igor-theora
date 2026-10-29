package agent

type Disposition struct {
	Finding int    `json:"finding"`
	Action  string `json:"action"`
	Reason  string `json:"reason"`
	Cause   string `json:"cause,omitempty"`
}

type PriorFinding struct {
	Finding  int    `json:"finding"`
	Resolved bool   `json:"resolved"`
	Reason   string `json:"reason"`
}

type Finding struct {
	Reraises int    `json:"reraises,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Summary  string `json:"summary"`
	Reason   string `json:"reason"`
	Trigger  string `json:"trigger,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

type Cause struct {
	Prior []PriorFinding `json:"prior"`
}

type Review struct {
	Prior    []PriorFinding `json:"prior"`
	Verdict  string         `json:"verdict"`
	Findings []Finding      `json:"findings"`
	Summary  string         `json:"summary"`
}
