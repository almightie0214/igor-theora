package gitops

import (
	"context"
	"reflect"
	"testing"
)

func TestCheckoutFilesIncludesUntrackedAndRenamePaths(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	gitTest(t, dir, "mv", "file", "renamed file.txt")
	put(t, dir, "nested/untracked file.txt", "user\n")
	files, err := r.checkoutFiles(context.Background(), dir)
	if err != nil || !reflect.DeepEqual(files, []string{"renamed file.txt", "nested/untracked file.txt"}) {
		t.Fatalf("paths: %q %v", files, err)
	}
}
