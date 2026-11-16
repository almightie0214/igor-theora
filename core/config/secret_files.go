package config

func SecretDirs() ([]string, error) {
	dir, err := SecretsDir()
	if err != nil {
		return nil, err
	}
	return []string{dir}, nil
}
