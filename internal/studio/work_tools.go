package studio

// WorkToolNames intersects a Crew-owned ceiling with Studio's implemented native
// schema and the configured process capability. This never grants authority.
func WorkToolNames(ceiling []string, process bool) []string {
	var out []string
	for _, tool := range nativeToolDefinitions(ceiling) {
		if tool.Name == "process.run" && !process {
			continue
		}
		out = append(out, tool.Name)
	}
	return out
}
