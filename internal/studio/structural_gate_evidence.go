package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type structuralReport struct {
	Schema  int    `json:"schema_version"`
	Policy  string `json:"policy_revision"`
	Root    string `json:"root"`
	Summary struct {
		Complete bool `json:"complete"`
		Blocking int  `json:"blocking_findings"`
		Soft     int  `json:"soft_warnings"`
	} `json:"summary"`
	Findings []struct {
		Severity string `json:"severity"`
		Excepted bool   `json:"excepted"`
	} `json:"findings"`
	Errors []json.RawMessage `json:"errors"`
}

func validateStructuralReport(report structuralReport) error {
	if report.Schema != 1 || report.Policy == "" || report.Root != "." || report.Findings == nil || report.Errors == nil {
		return errors.New("invalid checker report envelope")
	}
	blocking, soft := 0, 0
	for _, finding := range report.Findings {
		switch finding.Severity {
		case "soft":
			soft++
		case "hard":
			if !finding.Excepted {
				blocking++
			}
		default:
			return errors.New("unknown checker finding severity")
		}
	}
	if blocking != report.Summary.Blocking || soft != report.Summary.Soft {
		return errors.New("checker summary contradicts findings")
	}
	return nil
}

// Keep stdout verbatim, including every soft finding, for Review. Exit alone is
// never a pass: malformed/incomplete reports remain operational failures.
func classifyStructuralGate(a *StructuralGateArtifact) error {
	var report structuralReport
	if err := json.Unmarshal(a.Check.Stdout, &report); err != nil {
		return errors.New("checker did not emit a JSON report")
	}
	if err := validateStructuralReport(report); err != nil {
		return err
	}
	a.PolicyRevision, a.SoftWarnings = report.Policy, report.Summary.Soft
	if !report.Summary.Complete || len(report.Errors) != 0 {
		return errors.New("checker report is operationally incomplete")
	}
	switch a.Check.ExitCode {
	case 0:
		if report.Summary.Blocking != 0 {
			return errors.New("checker pass contradicts blocking findings")
		}
		a.Outcome = StructuralGatePass
	case 1:
		if report.Summary.Blocking == 0 {
			return errors.New("checker violation lacks blocking findings")
		}
		a.Outcome = StructuralGateViolation
	default:
		return errors.New("checker operational failure exit")
	}
	return nil
}

func retainStructuralGate(slot string, a StructuralGateArtifact) (StructuralGateReference, error) {
	path := filepath.Join(slot, "receipt.json")
	if err := writeCandidateRecord(path, a); err != nil {
		return StructuralGateReference{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return StructuralGateReference{}, err
	}
	return StructuralGateReference{Path: path, Digest: sha256.Sum256(data)}, nil
}

// ReadStructuralGate consumes sealed content-addressed evidence without rerunning
// build/check. The trusted caller carries this reference, not a mutable latest
// report path, into Review. Scratch retention lasts through candidate review.
func ReadStructuralGate(ref StructuralGateReference) (StructuralGateArtifact, error) {
	var a StructuralGateArtifact
	data, err := os.ReadFile(ref.Path)
	if err != nil {
		return a, err
	}
	if sha256.Sum256(data) != ref.Digest || json.Unmarshal(data, &a) != nil {
		return a, errors.New("gate evidence digest mismatch")
	}
	canonical, err := json.Marshal(a)
	if err != nil || !bytes.Equal(data, append(canonical, '\n')) {
		return StructuralGateArtifact{}, errors.New("noncanonical gate evidence")
	}
	return a, nil
}
