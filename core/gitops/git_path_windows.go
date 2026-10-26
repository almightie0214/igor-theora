package gitops

import "golang.org/x/sys/windows/registry"

func installedGitPaths() []string {
	var paths []string
	for _, source := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
		{registry.CURRENT_USER, `Environment`},
	} {
		key, err := registry.OpenKey(source.root, source.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, err := key.GetStringValue("Path")
		key.Close()
		if err != nil {
			continue
		}
		value, err = registry.ExpandString(value)
		if err == nil {
			paths = append(paths, value)
		}
	}
	return paths
}
