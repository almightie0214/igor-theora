//go:build !windows

package permission

func remoteVolume(string) bool { return false }
