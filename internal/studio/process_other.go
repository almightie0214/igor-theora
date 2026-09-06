//go:build (!windows && !linux) || !amd64

package studio

func executeProcess(_ processRequest, r *processReceipt) {
	r.Status = ToolFailed
	r.Error = "unsupported process platform"
}
