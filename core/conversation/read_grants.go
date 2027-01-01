package conversation

import (
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// readGrants lists what a sandbox is let read so that commands work in their folders: that of the conversation, where it
// starts, those that take only new entries, those of commands elsewhere, which the policy names, and the repository that a
// linked checkout shares. On Windows its account reads nothing that only the person may, such as a project in their profile.
// Called under boxMu.
func (l *live) readGrants(home string, r boxRecord, p sandbox.Policy) []string {
	folders := slices.Concat([]string{l.c.Folder}, r.Create, p.ReadOnly)
	for _, folder := range slices.Concat(folders, r.Write) {
		if link, err := permission.ReadLink(folder); err == nil && link.Shared != "" {
			folders = append(folders, link.Shared)
		}
	}
	// A grant goes to every file in a folder and is taken back with the sandbox, so none is given twice. What may be written
	// can be read, also by what the conversation keeps. Secrets and what Theora keeps for itself stay closed.
	settled := slices.Concat(r.Write, p.DenyRead, sandbox.Secrets(l.Profile), config.PrivateDirs(home))
	if g := l.retained[l.c.ID]; g != nil {
		settled = append(settled, g.roots...)
	}
	var grants []string
	for _, folder := range folders {
		real, err := gitops.PhysicalPath(folder)
		if err != nil || inside(real, l.Profile) { // It is gone, or holds all that the person has in their profile.
			continue
		}
		if slices.ContainsFunc(settled, func(root string) bool { return inside(root, real) }) || !sandbox.NeedsReadGrant(real) {
			continue
		}
		grants, settled = append(grants, real), append(settled, real)
	}
	return grants
}

// readsAway gives the folder of a command that writes nothing when the sandbox reads it only by a grant and it is no part of
// the conversation's own. It is the repository's where that is closed as well, for Git reads from there.
func (l *live) readsAway(p shellPlan) string {
	if p.root != "" || inside(l.c.Folder, p.dir) || !sandbox.NeedsReadGrant(p.dir) {
		return ""
	}
	if top, err := gitTop(p.dir); err == nil && top != "" && sandbox.NeedsReadGrant(top) {
		return top
	}
	return p.dir
}

// nextReadsLocked lists the folders of commands elsewhere that the sandbox of a command is let read. For one that the present
// sandbox does not read it takes a new one, as when what it may write changed.
func (x *executor) nextReadsLocked(away string, changed bool) ([]string, bool) {
	var reads []string
	if x.current != nil {
		reads = x.current.reads
	}
	if away == "" || slices.Contains(reads, away) {
		return reads, changed
	}
	return append(slices.Clip(reads), away), true
}
