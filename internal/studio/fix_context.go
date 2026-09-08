package studio

// Accounting retains predecessor checkpoints for audit. An isolated Fixer's
// provider context must not inherit those private bytes through budget guidance.
func fixContextBudget(m RunManifest, b BudgetSummary) BudgetSummary {
	if f := m.Admission.Fix; f != nil && f.Resumed && b.CheckpointRun == f.PreviousRun {
		return b
	}
	if m.Admission.Fix != nil && m.Admission.Fix.Mode == "isolated_fixer" && b.CheckpointRun != m.ID {
		b.CheckpointRun = ""
		b.Checkpoint = ProgressCheckpoint{}
		b.RemainingWork = "address confirmed review findings"
	}
	return b
}
