package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDigestArchiveInterruptionKeepsCurrentEdition(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	before := digestText("0", "Imported lessons without log pairs")
	f.write(".theora/lessons/digest.md", before)
	seedCurator(f, 20)
	id := stageDigestEdition(t, f, before)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	rows := curateRuns(t, f)
	if len(rows) != 1 || rows[0].ID != id || rows[0].Failure != graph.Interrupted {
		t.Fatal("curate run not reset", rows)
	}
	batch, err := f.e.curatorInput(f.ctx)
	if err != nil || batch.digest != before || batch.through != 20 || len(batch.pairs) != 20 {
		t.Fatal("restart lost imported digest", batch, err)
	}
	if lessonFile(t, f, "digest.md") != before || lessonFile(t, f, "digest-0.md") != before {
		t.Fatal("archive removed the current edition")
	}
	a := &attemptState{task: f.task("t1"), stage: "prepare"}
	if given := f.e.readLessons(f.ctx, a, ""); !strings.Contains(given, "Imported lessons without log pairs") {
		t.Fatal("prepare lost imported lessons", given)
	}
	// Retrying must tolerate the complete pre-existing archive and replace the
	// current path, without mutating the archive's linked bytes.
	after := digestText("20", "Imported lessons plus new pairs")
	if err := f.e.writeDigest(f.ctx, batch, after); err != nil {
		t.Fatal(err)
	}
	if lessonFile(t, f, "digest.md") != after || lessonFile(t, f, "digest-0.md") != before {
		t.Fatal("publication changed or lost an edition")
	}
}

// Leave an open run and staged output at the actual archive/publication seam.
func stageDigestEdition(t *testing.T, f *fixture, before string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "curate", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	staged, err := os.CreateTemp(f.e.lessonsDir(), "digest-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := staged.WriteString(digestText("20", "Unpublished output")); err != nil {
		t.Fatal(err)
	}
	if err := staged.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archiveDigest(f.e.lessonsDir(), before); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDigestArchiveFailureKeepsCurrentEdition(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	before := digestText("0", "Imported lessons")
	f.write(".theora/lessons/digest.md", before)
	f.write(".theora/lessons/digest-0.md", "different archive")
	if err := replaceDigest(f.e.lessonsDir(), before, digestText("20", "New")); err == nil {
		t.Fatal("archive collision was ignored")
	}
	if lessonFile(t, f, "digest.md") != before {
		t.Fatal("archive failure lost current digest")
	}
	files, err := filepath.Glob(filepath.Join(f.e.lessonsDir(), "digest-*.tmp"))
	if err != nil || len(files) != 0 {
		t.Fatal("failed publication left temporary output", files, err)
	}
}
