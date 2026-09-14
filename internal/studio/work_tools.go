package studio

// WorkToolNames intersects a Crew-owned ceiling with Studio's implemented native
// schema and the configured process capability. This never grants authority.
func WorkToolNames(ceiling []string, kind string, process bool) []string {
	// Sealed conflict/prerequisite analysis consumes its admitted evidence only.
	// It has no filesystem Tool execution scope even if Crew permits reads.
	if kind == "analysis" {
		return nil
	}
	var out []string
	for _, tool := range nativeToolDefinitions(ceiling) {
		if tool.Name == "process.run" && !process {
			continue
		}
		out = append(out, tool.Name)
	}
	return out
}
