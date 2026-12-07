package testdir

import "sync"

var baseDir = sync.OnceValues(repoBase)
