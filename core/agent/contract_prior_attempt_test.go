package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPriorAttempt(t *testing.T) {
	t.Parallel()
	t.Run("LargePatchSummaryAndPacket", checkPriorAttemptLargePatch)
	t.Run("PatchAbsent", checkPriorAttemptPatchAbsent)
	t.Run("EmptyPatchFile", checkPriorAttemptEmptyPatch)
	t.Run("PatchReadFailure", checkPriorAttemptReadFailure)
	t.Run("PatchParsingEdgeCases", checkPriorAttemptEdgeCases)
	t.Run("ReadFileReadsSalvagePath", checkPriorAttemptReadFile)
}

func writeLargeSalvagePatch(t *testing.T, dir string) (string, []PatchFile, []string) {
	t.Helper()
	var b strings.Builder
	var want []PatchFile
	var sentinels []string
	// 37 large text files + 1 binary + 1 rename + 1 quoted UTF-8 file = 40 files, >170,000 bytes.
	payload := strings.Repeat("salvage_body_token_", 16)
	for i := 1; i <= 37; i++ {
		name := fmt.Sprintf("pkg/mod%02d/file_%02d.go", i%5, i)
		added, deleted := 10+i%7, 2+i%4
		fmt.Fprintf(&b, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n", name, name, name, name, deleted+1, added+1)
		b.WriteString(" package mod\n")
		for d := 0; d < deleted; d++ {
			fmt.Fprintf(&b, "-old_%02d_%02d_%s\n", i, d, payload)
		}
		for a := 0; a < added; a++ {
			fmt.Fprintf(&b, "+new_%02d_%02d_%s\n", i, a, payload)
		}
		want = append(want, PatchFile{Path: name, Added: added, Deleted: deleted})
		if i == 1 || i == 20 || i == 37 {
			sentinels = append(sentinels, fmt.Sprintf("new_%02d_00_%s", i, payload))
		}
	}
	b.WriteString("diff --git a/assets/logo.png b/assets/logo.png\nnew file mode 100644\nindex 0000000..e2613b3\nGIT binary patch\nliteral 5\nMcmZQzWMcjg009&M1^@s6\n\nliteral 0\nHcmV?d00001\n\n")
	want = append(want, PatchFile{Path: "assets/logo.png", Binary: true})

	b.WriteString("diff --git a/old name.txt b/new name.txt\nsimilarity index 100%\nrename from old name.txt\nrename to new name.txt\n")
	want = append(want, PatchFile{Path: "new name.txt"})

	b.WriteString("diff --git \"a/\\355\\225\\234\\352\\270\\200 \\355\\214\\214\\354\\235\\274.txt\" \"b/\\355\\225\\234\\352\\270\\200 \\355\\214\\214\\354\\235\\274.txt\"\nnew file mode 100644\nindex 0000000..f11e853\n--- /dev/null\n+++ \"b/\\355\\225\\234\\352\\270\\200 \\355\\214\\214\\354\\235\\274.txt\"\t\n@@ -0,0 +1,2 @@\n+korean_sentinel_line_1\n+korean_sentinel_line_2\n")
	want = append(want, PatchFile{Path: "한글 파일.txt", Added: 2, Deleted: 0})
	sentinels = append(sentinels, "korean_sentinel_line_1")

	if b.Len() <= 170000 {
		t.Fatalf("fixture patch size = %d; want > 170000", b.Len())
	}
	patchPath := filepath.Join(dir, "g1--t1--a1.patch")
	if err := os.WriteFile(patchPath, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return patchPath, want, sentinels
}

func checkPriorAttemptLargePatch(t *testing.T) {
	t.Parallel()
	patchPath, wantFiles, sentinels := writeLargeSalvagePatch(t, t.TempDir())
	files, err := SummarizePatch(patchPath)
	if err != nil {
		t.Fatalf("SummarizePatch: %v", err)
	}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Fatalf("SummarizePatch count=%d want=%d\ngot:  %+v\nwant: %+v", len(files), len(wantFiles), files, wantFiles)
	}

	for _, role := range []string{"implementer", "reviewer"} {
		t.Run(role, func(t *testing.T) {
			packet := BuildPacket(PacketInput{
				Role: role, GoalTitle: "goal", GoalSpec: "spec",
				TaskID: "t1", TaskTitle: "task", TaskSpec: "task spec",
				Previous: &PreviousAttempt{
					Failure: "gate_failed", Summary: "attempt 1 summary",
					SalvagePath: patchPath, SalvageFiles: files,
					GateOutput: "gate failure summary",
				},
			})
			prev := previousSection(t, packet)
			if len(prev) >= 8000 {
				t.Fatalf("previous attempt section too large: %d bytes", len(prev))
			}
			for _, want := range []string{
				"Failure: gate_failed\n",
				"Summary: attempt 1 summary\n",
				"Path: " + patchPath + "\n",
				"`read_file`",
				"Changed files (40):\n",
				"- pkg/mod01/file_01.go (+11 -3)\n",
				"- assets/logo.png (binary)\n",
				"- new name.txt (+0 -0)\n",
				"- 한글 파일.txt (+2 -0)\n",
			} {
				if !strings.Contains(prev, want) {
					t.Errorf("%s previous section missing %q:\n%s", role, want, prev)
				}
			}
			for _, absent := range append([]string{"diff --git", "@@ -1,"}, sentinels...) {
				if strings.Contains(prev, absent) {
					t.Errorf("%s previous section leaked diff content %q", role, absent)
				}
			}
			hasGate := strings.Contains(prev, "gate failure summary")
			if role == "implementer" && !hasGate {
				t.Error("implementer previous section missing gate summary")
			}
			if role == "reviewer" && hasGate {
				t.Error("reviewer previous section leaked gate summary")
			}
		})
	}
}

func checkPriorAttemptPatchAbsent(t *testing.T) {
	t.Parallel()
	packet := BuildPacket(PacketInput{
		Role: "implementer",
		Previous: &PreviousAttempt{
			Failure: "no_submit", Summary: "stopped early", GateOutput: "none",
		},
	})
	prev := previousSection(t, packet)
	if !strings.Contains(prev, "Salvage patch: (none)\n") {
		t.Fatalf("missing absent-patch marker:\n%s", prev)
	}
	for _, absent := range []string{"Path:", "Changed files", "`read_file`"} {
		if strings.Contains(prev, absent) {
			t.Errorf("absent patch included %q:\n%s", absent, prev)
		}
	}
}

func checkPriorAttemptEmptyPatch(t *testing.T) {
	t.Parallel()
	patchPath := filepath.Join(t.TempDir(), "empty.patch")
	if err := os.WriteFile(patchPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	files, err := SummarizePatch(patchPath)
	if err != nil {
		t.Fatalf("SummarizePatch empty file: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("empty file produced files: %+v", files)
	}
	packet := BuildPacket(PacketInput{
		Role:     "implementer",
		Previous: &PreviousAttempt{Failure: "gate_failed", SalvagePath: patchPath, SalvageFiles: files},
	})
	prev := previousSection(t, packet)
	for _, want := range []string{"Path: " + patchPath + "\n", "Changed files (0): (none)\n"} {
		if !strings.Contains(prev, want) {
			t.Errorf("empty patch section missing %q:\n%s", want, prev)
		}
	}
}

func checkPriorAttemptReadFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, tc := range []struct {
		name, path string
	}{
		{"missing file", filepath.Join(dir, "does-not-exist.patch")},
		{"directory path", dir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := SummarizePatch(tc.path)
			if err == nil {
				t.Fatalf("SummarizePatch(%q) succeeded with %+v; want error", tc.path, files)
			}
			if files != nil {
				t.Fatalf("SummarizePatch(%q) returned files %+v on error", tc.path, files)
			}
		})
	}
}

func checkPriorAttemptEdgeCases(t *testing.T) {
	t.Parallel()
	longAdded := "+" + strings.Repeat("x", 120*1024)
	patch := strings.Join([]string{
		"diff --git a/normal.go b/normal.go",
		"index de98044..bfa5ea0 100644",
		"--- a/normal.go",
		"+++ b/normal.go",
		"@@ -1,3 +1,5 @@",
		" a",
		"-b",
		"+--- a/fake",
		"++++ b/fake",
		longAdded,
		"\\ No newline at end of file",
		"diff --git a/del.txt b/del.txt",
		"deleted file mode 100644",
		"--- a/del.txt",
		"+++ /dev/null",
		"@@ -1 +0,0 @@",
		"-gone",
		"diff --git a/space file.txt b/space file.txt",
		"--- a/space file.txt\t",
		"+++ b/space file.txt\t",
		"@@ -1 +1,2 @@",
		" hello",
		"+world",
		"diff --git a/empty.txt b/empty.txt",
		"new file mode 100644",
		"index 0000000..e69de29",
		"diff --git a/img.bin b/img.bin",
		"Binary files a/img.bin and b/img.bin differ",
		"",
	}, "\r\n")
	patchPath := filepath.Join(t.TempDir(), "edge.patch")
	if err := os.WriteFile(patchPath, []byte(patch), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := SummarizePatch(patchPath)
	if err != nil {
		t.Fatalf("SummarizePatch: %v", err)
	}
	want := []PatchFile{
		{Path: "normal.go", Added: 3, Deleted: 1},
		{Path: "del.txt", Added: 0, Deleted: 1},
		{Path: "space file.txt", Added: 1, Deleted: 0},
		{Path: "empty.txt", Added: 0, Deleted: 0},
		{Path: "img.bin", Binary: true},
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("SummarizePatch =\n%+v\nwant:\n%+v", files, want)
	}
}

func checkPriorAttemptReadFile(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	salvageDir := filepath.Join(t.TempDir(), ".theora", "salvage")
	if err := os.MkdirAll(salvageDir, 0700); err != nil {
		t.Fatal(err)
	}
	patchPath, _, _ := writeLargeSalvagePatch(t, salvageDir)
	out, denied := invokeTool(t, Spec{Role: "implementer", Worktree: worktree}, "read_file", map[string]any{
		"path": patchPath, "offset": 1, "limit": 10,
	})
	if denied {
		t.Fatalf("implementer read_file denied for salvage path %q: %s", patchPath, out)
	}
	if !strings.Contains(out, "diff --git a/pkg/mod01/file_01.go b/pkg/mod01/file_01.go") {
		t.Fatalf("read_file did not return salvage diff content:\n%s", out)
	}
}

func previousSection(t *testing.T, packet string) string {
	t.Helper()
	start := strings.Index(packet, "\n# Previous attempt\n")
	if start < 0 {
		t.Fatalf("packet missing # Previous attempt:\n%s", packet)
	}
	rest := packet[start+1:]
	if end := strings.Index(rest, "\n# Finish\n"); end >= 0 {
		return rest[:end]
	}
	if end := strings.Index(rest, "\n# Implementer claims\n"); end >= 0 {
		return rest[:end]
	}
	return rest
}
