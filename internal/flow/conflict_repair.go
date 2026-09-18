package flow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

var ErrConflictRepair = errors.New("conflict_repair_admission_rejected")

// ConflictRepairPolicy is pinned by trusted graph publication, never by a
// Conductor proposal. Common Investigation application consumes this policy.
type ConflictRepairPolicy struct {
	PrerequisiteRecovery                                                 bool `json:",omitempty"`
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	MaxRepairs                                                           uint32
	Allowed                                                              []ConflictRepairAction
}

// ConflictRepairMaterial is an internal workflow-build value for common
// Investigation apply. It is not persisted on the Fix node and grants no Studio
// execution authority; the emitted fix_assignment Artifact does that later.
type ConflictRepairMaterial struct {
	Command              ConflictRepairCommand
	Source               IntegrationConflictNotification
	Analysis             NodeID
	Implementation       ArtifactBinding
	ImplementationDigest [32]byte
}

func validateRepairCommand(c ConflictRepairCommand) error {
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return err
	}
	copy := c
	copy.CommandID, copy.Digest = "", [32]byte{}
	digest := sha256.Sum256(canonicalJSON(copy))
	if digest != c.Digest || c.CommandID != c.Incident+"/repair/"+hex.EncodeToString(digest[:]) {
		return ErrConflictRepair
	}
	for _, value := range []string{string(c.Goal), string(c.Task), c.Incident, c.Notification, c.Reason} {
		if !validIntegrationKey(value) {
			return ErrConflictRepair
		}
	}
	return nil
}
