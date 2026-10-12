package engine

import ()

func attachPushGit(f *fixture, upstream bool) (*pushGit, string) {
	remote := f.t.TempDir()
	if upstream {
		f.gitCmd("init", "--bare", remote)
		f.gitCmd("remote", "add", "origin", remote)
		f.gitCmd("push", "-u", "origin", "main")
	}
	g := &pushGit{Git: f.git, engine: f.e}
	f.e.deps.Git = g
	return g, remote
}
