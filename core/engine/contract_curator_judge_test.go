package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func caseCuratorPublicationFailureKeepsDigest(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseCuratorPublicationFailureKeepsDigest)
}

func bubblecaseCuratorPublicationFailureKeepsDigest(t *testing.T) {

	f := newCurator(t)
	seedCurator(f, 20)
	before := digestText("0", "Current")
	f.write(".theora/lessons/digest.md", before)
	if err := os.Mkdir(filepath.Join(f.e.lessonsDir(), "digest-0.md"), 0700); err != nil {
		t.Fatal(err)
	}
	checkCurator(t, f)
	waitCurator(t, f)
	if curateRuns(t, f)[0].Status != "failed" || lessonFile(t, f, "digest.md") != before {
		t.Fatal("publication failure lost current edition")
	}
	entries, err := os.ReadDir(f.e.lessonsDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatal("left staged output")
		}
	}
}
