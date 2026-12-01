package engine

import "runtime/debug"

// BuildRevision is set by the linker to identify this binary.
var BuildRevision string

func BinaryRevision() string {
	if BuildRevision != "" {
		return BuildRevision
	}
	return embeddedRevision()
}

func embeddedRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return setting.Value
		}
	}
	return ""
}
