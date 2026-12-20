package conversation

// hookLine runs a plugin hook in the worker's shell, which is Git Bash on Windows.
func hookLine(line string, _ map[string]string) (string, error) { return line, nil }
