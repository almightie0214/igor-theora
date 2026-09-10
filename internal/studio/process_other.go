//go:build (!windows && !linux) || !amd64

package studio

import "context"

func processEnvironment() ([]string, error) { return []string{}, nil }

func executeProcess(_ context.Context, _ processRequest, r *processReceipt) {
	r.Status = ToolFailed
	r.Error = "unsupported process platform"
}
