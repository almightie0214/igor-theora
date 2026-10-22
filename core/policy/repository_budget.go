package policy

import "os"

// Engine-approved budget overrides must not affect fixture or console reads.
func repositoryBudget(root string) (Budget, error) {
	if file := os.Getenv("THEORA_BUDGET_FILE"); file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return Budget{}, err
		}
		return ParseBudget(data)
	}
	return ReadBudget(root)
}
